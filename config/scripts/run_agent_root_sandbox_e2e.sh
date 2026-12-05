#!/usr/bin/env bash
# Run the root-sandbox witness only on the dedicated, disposable Actions VM.
set -euo pipefail

[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted ]]
[[ "$EUID" != 0 && "$#" == 2 ]]
suite="$1"
core="$2"
[[ -x "${suite}" && -x "${core}" ]]
: "${ANIXOPS_AGENT_ROOT:?}" "${ANIXOPS_AGENT_E2E_LOGDIR:?}"

name="r34-e2e-$(openssl rand -hex 6)"
state="/var/lib/${name}"
lib="/usr/lib/${name}"
conf="/etc/${name}"
runtime="/run/${name}"
units=/run/systemd/system
runner="$(id -un)"
for path in "${state}" "${lib}" "${conf}" "${runtime}" "/run/netns/${name}" \
  "${units}/${name}.service" "${units}/${name}.service.d" \
  "${units}/${name}-updater.service" "${units}/${name}-updater.service.d" \
  "${units}/${name}-updater.path" "${units}/${name}-updater.path.d"; do
  [[ ! -e "${path}" && ! -L "${path}" ]]
done

owned_dirs=()
owned_dropins=()
runtime_inode=""
runtime_owned=0
namespace_owned=0
units_may_exist=0

reserve_dir() {
  local path="$1"
  sudo mkdir -- "${path}"
  owned_dirs+=("${path}")
}

cleanup() {
  local status=$? cleanup_status=0 reload_needed=0
  trap - EXIT
  set +e

  cleanup_step() {
    local step_status
    "$@" && return 0
    step_status=$?
    printf 'Root sandbox cleanup failed (%d):' "${step_status}" >&2
    printf ' %q' "$@" >&2
    printf '\n' >&2
    cleanup_status=1
  }

  local unit log current_inode
  if ((units_may_exist)); then
    for unit in "${name}-updater.path" "${name}-updater.service" "${name}.service"; do
      if [[ -f "${units}/${unit}" ]]; then
        reload_needed=1
        cleanup_step sudo timeout 20s systemctl stop "${unit}"
        if ((status != 0 || cleanup_status != 0)); then
          sudo journalctl --unit "${unit}" --no-pager -n 100 >>"${ANIXOPS_AGENT_E2E_LOGDIR}/root-units.log" 2>&1
        fi
        cleanup_step sudo rm -- "${units}/${unit}"
      fi
    done
    for unit in "${name}-updater.service" "${name}.service"; do
      if [[ -f "${units}/${unit}.d/e2e.conf" ]]; then
        reload_needed=1
        cleanup_step sudo rm -- "${units}/${unit}.d/e2e.conf"
      fi
    done
  fi
  for log in root-agent.log root-updater.log; do
    if [[ -f "${state}/${log}" ]]; then
      sudo cat -- "${state}/${log}" >"${ANIXOPS_AGENT_E2E_LOGDIR}/${log}"
    fi
  done
  if ((reload_needed)); then
    cleanup_step sudo systemctl daemon-reload
  fi
  if ((namespace_owned)); then
    cleanup_step sudo ip netns delete "${name}"
  fi
  if ((runtime_owned)) && [[ -e "${runtime}" || -L "${runtime}" ]]; then
    # Stopping the service normally removes RuntimeDirectory. Only remove
    # a remaining directory if it is the inode reserved by this fixture.
    if current_inode="$(sudo stat -c '%d:%i' -- "${runtime}")" &&
      [[ -n "${runtime_inode}" && "${runtime_inode}" == "${current_inode}" ]]; then
      cleanup_step sudo rmdir -- "${runtime}"
    else
      printf 'Root sandbox cleanup could not verify ownership of %s\n' "${runtime}" >&2
      cleanup_status=1
    fi
  fi
  local path
  for path in "${owned_dropins[@]}"; do
    cleanup_step sudo rmdir -- "${path}"
  done
  for path in "${owned_dirs[@]}"; do
    cleanup_step sudo rm -rf -- "${path}"
  done
  if ((status != 0)); then
    exit "${status}"
  fi
  exit "${cleanup_status}"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

mkdir -p "${ANIXOPS_AGENT_E2E_LOGDIR}"
reserve_dir "${state}"
sudo chown -- "${runner}:$(id -gn)" "${state}"
sudo chmod 0700 -- "${state}"
reserve_dir "${lib}"
reserve_dir "${conf}"
sudo chmod 0755 -- "${lib}" "${conf}"
sudo mkdir -- "${runtime}"
runtime_owned=1
runtime_inode="$(sudo stat -c '%d:%i' -- "${runtime}")"
sudo install -m 0755 -o root -g root -- "${core}" "${lib}/core"
sudo ip netns add "${name}"
namespace_owned=1
sudo ip -n "${name}" link set lo up
for unit in "${name}-updater.service" "${name}.service"; do
  sudo mkdir -- "${units}/${unit}.d"
  owned_dropins+=("${units}/${unit}.d")
done
units_may_exist=1

# Go dependencies are downloaded before creating the namespace. Inside it,
# the test and its builds have only loopback and cannot reach external hosts.
sudo ip netns exec "${name}" runuser -u "${runner}" -- env \
  -u ANIXOPS_AGENT_E2E_POSTGRES_DSN -u ANIXOPS_AGENT_E2E_NETNS -u ANIXOPS_AGENT_E2E_BIN_DIR \
  PATH="${PATH}" GITHUB_ACTIONS=true GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
  ANIXOPS_AGENT_E2E=1 ANIXOPS_AGENT_ROOT="${ANIXOPS_AGENT_ROOT}" \
  ANIXOPS_ANIXCORE_BIN="${lib}/core" ANIXOPS_TCP_TUNE=0 \
  ANIXOPS_AGENT_E2E_ROOT_SANDBOX_NAME="${name}" \
  ANIXOPS_AGENT_E2E_LOGDIR="${ANIXOPS_AGENT_E2E_LOGDIR}" \
  "${suite}" -test.run '^TestRealAgentRootSandbox$' -test.v -test.timeout 20m
