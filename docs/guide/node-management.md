# 节点管理

## 概述

AnixOps Control 采用 Agent-first 节点管理架构，支持：
- 节点通过一次性注册凭据接入，之后只走 mTLS 控制流
- 多协议配置（单节点多协议）
- 实时在线状态
- 流量统计

节点接入（节点组、接入令牌、审批、证书）见 [Agent 接入](agent-onboarding.md)。
Agent 只通过 `anix.agent.v1` mTLS gRPC 控制流与 Control 通信；UniProxy、
`v2board` gRPC 服务和旧的注册/心跳 HTTP 接口都已删除，V2bX、XrayR 等第三方
节点程序无法再接入。

---

## 节点状态

节点在线状态来自它的控制流：

| 状态 | 条件 | 说明 |
|------|------|------|
| 在线 | 有控制流会话，或 `last_check_at > now - 300s` | 5 分钟内有心跳 |
| 离线 | `last_check_at <= now - 300s` | 超过 5 分钟无心跳 |
| 待激活 | `status = 0` | 新接入但未配置协议 |

`anix-control agents transports` 列出每个节点的连接方式。

---

## 协议配置

### 支持的协议类型

| 协议 | 标识 | 说明 |
|------|------|------|
| VMess | `vmess` | V2Ray VMess |
| VLESS | `vless` | V2Ray VLESS |
| Trojan | `trojan` | Trojan |
| Shadowsocks | `shadowsocks` | Shadowsocks |
| Hysteria2 | `hysteria2` | Hysteria2 |
| TUIC | `tuic` | TUIC |
| AnyTLS | `anytls` | AnyTLS |
| Snell | `snell` | Snell，TCP，自带加密，见下文 |
| Panabit iWAN | `iwan` | UDP 三层隧道，不加密，见下文 |

### Shadowsocks 2022 密钥

Shadowsocks 2022（`2022-blake3-*`）的客户端密码是「服务器密钥:用户密钥」。

- 服务器密钥：不变。协议没填 `server_key` 时仍按节点创建时间推导（子节点用父节点的），改了会让所有客户端失效。
- 用户密钥：旧的用户密钥由 UUID 推导，知道 UUID 就能算出来。用户第一次拉取订阅时，面板给他生成一个随机密钥（`v5_user_ss2022_key`），通过 `users.v1` 的 extra `ss2022_key` 下发到节点。协议修订 2 及以上的 Agent 把它作为第二个用户服务，旧密钥照常可用；订阅只在这些节点上给出新密钥，其余节点仍给旧密钥。老用户不用做任何事，重新拉取订阅就会换成新密钥。
- 同一用户在同一节点同时用新旧两个密钥时，内核按用户计的限速和设备数会各算一份。

### Snell

`snell` 协议由 anix-agent 的 anixcore 内核提供（networkcore_anixops `crates/inbound-snell`）。它跑在 TCP 上，自带加密，不配 TLS，也不选传输层。

协议设置（`settings`）：

| 字段 | 默认 | 说明 |
|------|------|------|
| `psk` | 无，必填 | 本协议所有用户共用的预共享密钥，1–255 字节（版本 6 至少 12 字节），不能有空白、控制字符和逗号。管理端新建时随机生成，保存后显示为 `********` |
| `version` | `4` | 1–6。版本 4 的节点同时接受版本 5 的客户端 |
| `obfs` | 空 | `http`，只用于版本 1–4 |
| `mode` | 空 | 只用于版本 6：`default`、`unshaped`、`unsafe-raw` |

- 用户：内核的 Snell 入站是「一个 PSK + 每个用户一个用户密钥」。用户密钥就是用户的 UUID（Surge 的 `userkey`），节点按用户统计流量和在线 IP；用户到期后节点不再认他的密钥。没有用户密钥、或密钥不认识的连接会被直接关闭。
- 订阅：只有 Surge 格式给出 Snell 节点（`snell, 地址, 端口, psk=…, version=…, userkey=…`），其他格式不输出。
  - `userkey` 这个参数名来自内核的协议规格（networkcore_anixops `docs/protocols/snell.md` §8）。Surge 公开手册的 Snell 策略参数里没有它，**还没有用真实的 Surge 客户端验证过**：Surge 如果不发送用户密钥，就连不上节点。上线前先验证。
  - sing-box 1.14 起有 `snell` 出站和 `userkey` 字段（版本 4 和 6），是文档里写明支持多用户服务端的客户端。Control 的 sing-box 格式还没有输出它（AnyTLS 也一样）：旧版 sing-box 遇到不认识的出站类型会拒绝整份配置。
- 版本要求：Agent 协议修订 3 及以上（见 `docs/reference/agent-versioning.md`），内核需带 snell 入站。snell 入站在内核 v0.2.0 之后才加入，写这段时还没有带它的 anx-node 发行版：已发行的内核会拒绝这个入站，而兼容性判断不会提示。旧 Agent 收到 Snell 协议会回报 `config_invalid`，节点上的其他协议照常运行。

### Panabit iWAN

`iwan` 协议由 anix-agent 的 anixcore 内核提供（networkcore_anixops `docs/protocols/iwan.md` §12），接入 iwand、OpenWrt、Panabit 等 iWAN 客户端。用户的流量进入节点后和其他协议一样走「转发 → 分流」的 egress 路由。**iWAN 没有加密和完整性校验**，只适合可信线路；管理端表单会标出这一点。

协议设置（`settings`）：

| 字段 | 默认 | 说明 |
|------|------|------|
| `pool` | `10.66.0.0/16` | 用户地址池，IPv4 /8 到 /30，第一个地址是网关（ping 和 DNS） |
| `mtu` | `1400` | 576 到 1600 |
| `dns_upstream` | `1.1.1.1` | 网关 DNS 转发的上游，IP 或 IP:端口 |
| `allow_encrypt` | `true` | 是否允许客户端请求 XOR 掩码（不是加密） |
| `allow_client_to_client` | `false` | 用户之间能否互访 |
| `fixed_addresses` | `{}` | 面板用户 id → 固定地址，须在地址池内、不是网关，且不能重复 |

用户的登录名是面板用户 id，口令是 UUID 去掉连字符后的前 16 位（小写）。用户在订阅页选择 iWAN 格式（`/s/<token>?type=iwan`）得到 iwand 的配置文件，每个 iWAN 节点一节（服务器、端口、用户名、口令、MTU、加密），固定地址写在注释里；OpenWrt 和 Panabit 客户端按其中的值手工填写。iWAN 节点不出现在其他订阅格式里；只有 iWAN 节点的订阅在 V2Ray / Shadowrocket 格式下会改给 iWAN 格式。

### 配置优先级

节点配置按以下优先级解析：

1. **RawConfig** - 原始 JSON 配置（管理员高级模式）
2. **协议配置** - 从 `v5_node_protocol` 表构建
3. **默认配置** - 最小化启动配置

### 协议配置示例

```json
{
  "node_type": "vless",
  "server_port": 443,
  "host": "node1.example.com",
  "server_name": "node1.example.com",
  "network": "ws",
  "network_settings": {
    "path": "/ws"
  },
  "tls": 1,
  "tls_settings": {
    "server_name": "node1.example.com"
  },
  "flow": "xtls-rprx-vision",
  "routes": [],
  "base_config": {
    "push_interval": 60,
    "pull_interval": 60
  }
}
```

---

## 数据库表结构

### v5_node (节点表)

| 字段 | 类型 | 说明 |
|------|------|------|
| id | uint | 主键 |
| name | string | 节点名称 |
| host | string | 节点地址 |
| port | int | API 端口 |
| group_id | uint | 节点分组 |
| status | int | 状态: 0=待激活, 1=在线 |
| last_check_at | int64 | 最后心跳时间戳 |
| total_upload | int64 | 总上传流量 |
| total_download | int64 | 总下载流量 |
| api_key_hash | string | API Key 哈希 |
| secret_hash | string | Secret 哈希 |

### v5_node_protocol (协议表)

| 字段 | 类型 | 说明 |
|------|------|------|
| id | uint | 主键 |
| node_id | uint | 关联节点 |
| name | string | 协议名称 |
| type | string | 协议类型 |
| port | int | 监听端口 |
| enable | int | 是否启用 |
| tls | int | TLS 模式 |
| transport | string | 传输层协议 |
| settings | json | 协议配置 |
| tls_settings | json | TLS 配置 |
| transport_settings | json | 传输层配置 |

---

## 管理操作

### 查看节点列表

```bash
GET /api/v2/admin/nodes?page=1&size=20
GET /api/v2/admin/nodes?sort=last_check_at&order=desc   # 服务端排序
```

管理端「节点」页的表头排序由服务端完成（`sort` 可取 `id`、`name`、`host`、`cpu_usage`、`last_check_at` 等，
见 `docs/guide/api-reference.md`），排序写进页面 URL（`?sort=&order=`）；显示状态由最近心跳推算、协议数来自另一张表，
这两列不能排序。列表还显示每个节点 Agent 的连接方式（mTLS 流 / API 密钥流 / 旧版 / 第三方 / 离线）和证书状态，
节点页「概览」里有「Agent 连接」分组（连接方式、最近出现、证书到期与续期时间、吊销时间和原因）。

「服务状态」列显示机器遥测插件上报的 systemd 服务汇总：全部运行为「3/3 正常」，有失败为「N 个失败」，
没有失败但不全在运行为「2/3 运行中」，另有「无服务」「等待上报」「不支持」「数据过期」；悬停可看计数和上报时间。
列表加载后对当前页的节点发一次 `GET /api/v3/plugins/machine-telemetry/nodes/services?ids=…` 请求。
未开启服务采集的节点显示「—」；机器遥测包的宿主没有运行（系统设置 → 内置包）
或管理员没有 `machine-telemetry.api` 权限时，整列显示「—」，列表照常使用。这一列可以在表格设置里隐藏。
服务采集按节点在节点页「服务」分区开启，见 [`../architecture/package-reports.md`](../architecture/package-reports.md)。

节点页的「流量」分区画这个节点上传和下载随时间的变化（`GET /api/v4/kernel/nodes/:id/traffic`）：
24 小时、7 天、30 天按小时，90 天、1 年按日；上方是该范围的上传、下载、合计，图下可以切换成数据表。
「流量与监控 → 实时节点」里点一行（或行菜单的「查看流量」）会在侧边栏里显示同一张图。小时数据来自流量日志，
只保留到日志的保留期限（见 [`../reference/traffic-stats-operations.md`](../reference/traffic-stats-operations.md)）；
日数据来自每日统计，不受清理影响。

节点页的「诊断」分区（取代已删除的 NodeX Agents 页）在这台机器的 Agent 上运行允许的检查，走 Agent 控制流，
结果直接显示在页面上：「查看服务状态」「查看日志」（最近 100 / 500 / 1000 行）和「重启服务」（需要确认，
仅超级管理员）。目前允许的服务只有 `gost`。Agent 不在线，或版本不支持诊断时，分区只说明原因，不提供按钮。
转发节点的页面里同一个分区还有四项转发检查（监听、端口冲突、TCP 连接、UDP 探测），选一条这个节点承载的跳来检查。
每一次运行都记入操作日志（module `node_diagnostic`）；接口见 [API 参考](api-reference.md#节点诊断)。

节点页「凭据」分区的「轮换 Agent 凭据」用于节点身份可能泄露的时候（硬盘被盗、密钥留在构建机上）：
它吊销这个节点 Agent 持有的所有证书、注册记录和转发链路证书，签发一个一次性凭据并只显示一次，
节点离线也能轮换。仅超级管理员；停用的节点要先启用。不勾选「同时更换节点的 API 密钥」时，旧密钥仍然有效，
持有它的人仍然可以让 Agent 自行重新注册；勾选后所有仍用旧密钥轮询的进程都会失效，直到换上新密钥
（在同一分区「读取 API 密钥」）。步骤见 [Agent 安装](agent-onboarding.md#rotating-a-nodes-credentials)。

### 添加协议配置

```bash
POST /api/v2/admin/nodes/1/protocols
{
  "name": "VLESS-Reality",
  "type": "vless",
  "port": 443,
  "tls": 2,
  "transport": "tcp",
  "settings": "{\"flow\":\"xtls-rprx-vision\"}",
  "tls_settings": "{\"server_name\":\"www.google.com\",\"public_key\":\"...\"}"
}
```

### 多入口节点（多线路、IPv6 进 IPv4 出、厂商 NAT）

有些机器不止一个地址能连：例如上海的中转机有 CN2 和 9929 两条线，每条线有机器自带的
原生 IPv6，IPv4 则是厂商用 NAT 映射过来的公网地址（端口不同，要手动填）。这种节点在
节点页「协议」标签下的「入口」里，为每个地址加一个入口：

- **直连**：用户直接连这个地址，端口与协议端口相同（机器自带的 IPv6）。
- **NAT 映射**：厂商把公网地址的端口映射到机器上。端口映射每行一段，公网端口在前：
  `21000-21099 -> 30000-30099`、`20443 -> 443`。

节点有启用的入口时，订阅里每个协议按入口各出一条，名字是 `<节点> - <协议> | <入口>`，
地址和端口用入口的；NAT 入口没映射到的协议端口，这个入口下不出节点。没有入口的节点不变。
启用的协议若没有任何启用的入口覆盖它的端口，订阅里就完全没有它（协议仍显示在线），
「入口」上方会给出警告并列出这些协议；接口的 `uncovered_protocols` 也列出它们。
节点本身的配置不变，Agent（或者没有 Agent 的中转机上的转发程序）照旧监听协议端口。

IPv6 进、IPv4 出的中转机，转发不能用 nftables DNAT（它不能跨 IPv4/IPv6），要用 gost、
realm 这类用户态转发程序监听 `[::]`，再连 IPv4 的落地节点。

```bash
PUT /api/v4/kernel/nodes/proxy-60/entries
{
  "entries": [
    {"label": "CN2 v6", "kind": "direct", "host": "2001:db8::10"},
    {"label": "CN2 NAT", "kind": "nat", "host": "203.0.113.7",
     "port_map": [{"from": 30000, "to": 30099, "external": 21000}]}
  ]
}
```

整个列表一次替换（最多 32 个，空列表表示删掉全部入口），写入操作日志（模块 `node_entry`）。

---

## 故障排查

### 节点显示离线但实际已连接

**检查**: `anix-control agents transports` 中该节点是否为 `mtls`；不是则 Agent 没有用证书连上控制流，
查看 Agent 日志中的 `agent_cert_*` 拒绝码。

### 节点接入失败

**检查**: 操作日志中的 `agent_join_rejected` 记录了原因，常见的是节点组令牌已重置或过期、
节点组已满，或者 Agent 连不上控制流地址。

### 协议配置不生效

**检查**:
1. 协议是否已启用 (`enable = 1`)
2. 配置 JSON 格式是否正确
3. 节点是否已重新拉取配置

## 托管类型：大厂云

节点的托管类型有两种：`standard`（普通，默认）和 `big_cloud`（大厂云，如阿里云、腾讯云的国内云主机）。该功能目前只在开发版运行（功能名 `big-cloud-nft`）。

大厂云节点只运行 Agent，不安装 ANX 内核，也不提供任何协议入站；它通过节点组配置的大陆中继连接面板，只用 Agent 的 nftables 做转发（转发路由的跳必须使用 `ENGINE_NFTABLES`，否则以 `big_cloud_requires_nftables` 拒绝）。它不能加入网格，也不能成为网络模型中的线路、入口、出口或出口节点。

- 在节点编辑页选择“托管类型”。节点已有协议时不能改为大厂云，需先删除协议。
- 面板为大厂云节点生成的安装命令自动带 `--no-kernel`：安装脚本不安装内核，在配置中写入 `"NetworkOnly": true`，只在缺少 `nft` 时安装 nftables 软件包，不启动、不重载 `nftables.service`，也不修改 `/etc/nftables.conf`。可与 `--relay`、`--offline` 同用。
- 节点组未配置大陆中继时，节点页提示“大厂云节点未配置大陆中继”。Agent 版本不支持无内核 nftables 转发（设备能力 `kernel_forwards`）时，面板不下发转发规则，状态为“需升级 Agent”。
- Agent 上报主机防火墙信息：云厂商提示（普通节点检测到云厂商时提示“可设为大厂云”）、开机配置是否含 `flush ruleset`（重载会清掉面板规则，Agent 会自动恢复）、最近一次恢复时间，以及不属于 Agent 的 nftables 表中的 DNAT 规则。
- 大厂云节点上报的 DNAT 规则，只要该节点上没有路由占用同一监听端口，就自动收为转发路由（单跳 `ENGINE_NFTABLES`，同端口同目标的 tcp 与 udp 合并为一条，标签 `origin=adopted`）。端口已被路由占用时不收；规则消失时不会自动删除路由。
