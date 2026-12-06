# 组网：Control 与 Agent 的接口约定

状态：已与 Agent 约定（2026-11-25），Control 侧实现见 `internal/meshregion`，Agent 侧见 anix-agent `docs/mesh.md`。组网在节点内核中运行；Control 只做规划与展示。代码与文档统一称「组网」，标识符为 `mesh`；对接的现有程序称「现有组网程序」（Agent 中为 `existing`），不出现其产品名。

## 1. 能力协商

- Agent 在 `Hello.capabilities` 中列出 `Capability{name: "mesh", version: "v1"}`（`agentcontrol.CapabilityMesh`）。只有带内核的节点列出。
- Control 在门控功能 `mesh`（`internal/features`，发布版默认关闭）开启时，对列出该能力的 proxy 与 forward 节点回 `mesh.v1`；forward 节点同时获得 `package-reports.v1`。
- 下发不依赖协商；上报只在协商后接受。

## 2. 下发：配置成员 `mesh`

节点期望配置文档（两种格式）在节点属于已启用地区时带成员 `mesh`；不带该成员表示节点不运行组网，Agent 停止已运行的组网网络。

```json
{
  "networks": [
    {
      "id": "cn",
      "name": "mesh-cn",
      "kind": "managed",
      "native_keys": ["<静态公钥>"],
      "secret": "<网络密钥>",
      "secure_mode": true,
      "cipher": "aes-gcm",
      "address": "10.150.0.5/16",
      "role": "full",
      "listen": [{ "transport": "tcp", "port": 11010 }, { "transport": "udp", "port": 11010 }],
      "peers": [{ "server": "edge-1.example.com", "port": 11010, "transport": "tcp" }],
      "subnets": { "accept": [], "advertise": [] },
      "routing": { "policy": "latency", "paths": [] },
      "dns": { "enabled": true, "suffix": "mesh.internal", "names": [{ "name": "nas.cn", "address": "10.150.128.7" }] },
      "host_groups": [{ "cidr": "10.127.0.0/24", "gateway": "<实例 ID>", "backup_gateway": "<实例 ID>" }],
      "external_bridge": { "interface": "ext0", "routes": ["100.100.1.2/32", "192.168.50.0/24"], "allow": ["10.127.0.0/24", "10.150.128.7/32"] }
    }
  ],
  "takeover": { "process_names": [], "service_names": [], "config_paths": [] }
}
```

| 字段 | Control 的取值 |
|---|---|
| `id` | 地区代码，Agent 用作网络标识，去掉后其余字段即内核组网配置的扁平形式 |
| `name` / `secret` | `mesh-<代码>`；密钥由 Control 生成（`crypto/rand.Text`），只出现在下发的配置中；Control 库内封存保存（期望配置里只存引用，推送时才在内存中还原），下发给 Agent 的形态不变 |
| `kind` | 固定 `managed`：地区网络只接纳本方节点 |
| `native_keys` | 准入清单：该地区网络全部成员节点（第 3 节 Agent 上报的 `static_key`）与持有设备令牌的无 Agent 设备（第 4 节）的静态公钥，每项为 32 字节 X25519 公钥的标准 base64（带填充，44 个字符），排序去重。尚无公钥时为空列表，内核暂缓该网络但仍生成并上报本机公钥。任一公钥新增、变化或移出时，Control 立即推送该地区节点的配置，节点自身的新公钥先推送给其他成员、最后推送给该节点（规格 §8.3.1 第 6 条）；清单之外的对端握手被拒，失败原因 `peer_not_native` |
| `secure_mode` / `cipher` | 地区网络固定 `true`（R30）与 `aes-gcm` |
| `address` | 节点在该地区服务器段（网段前半）的固定地址，带地区前缀长度 |
| `role` / `listen` | 固定 `full`，监听 TCP 与 UDP 11010 |
| `peers` | 该地区其他边界节点的主机地址 |
| `subnets.advertise` | 仅边界节点：其他已启用地区的网段 |
| `routing` | `policy` 为 `latency`；`paths` 为自定义路径（内核能力 `mesh_paths`），仅出现在起点节点所属地区的网络中，每项为 `{"to_peer": "<虚拟地址>", "via": ["<虚拟地址>", …]}` 或 `{"to_subnet": "<CIDR>", "via": [...]}`，`via` 为 1–6 个途经节点地址；无路径或成员解析不到地址的路径不下发，`paths` 为 `[]`。Agent 对不列出 `mesh_paths` 的内核把 `paths` 置为 `[]` |
| `dns` | 内网域名（R28）：`suffix` 为面板设置的后缀；`names` 为全部地区的名称，`name` 写作「名称.地区代码」（不含后缀），来源为节点、设备、宿主组成员与网关局域网设备。重名的名称每个地址各下发一条，内核解析时返回全部地址并标出重名，面板同样标出「重名」。面板下发的名称优先于成员主机名。`resolver_address`：本地区的固定解析地址（规范 §15.9.2 第 8 条），见下文 |
| `host_groups` | 宿主组（R21、R25）：网关所属地区的网络中列出该组；`gateway` / `backup_gateway` 为网关与备用网关上报的实例 ID（见第 3 节 `instance_id`）。网关未上报实例 ID 时不下发该组，备用网关未上报时省略 `backup_gateway`；备用网关上报的实例 ID 与网关相同时同样省略 `backup_gateway` |
| `external_bridge` | 外部网络桥接（R36，规范 §15.12，内核能力 `mesh_external_bridge`）：只在桥接节点所属地区的网络中出现，非桥接节点不带该节。`interface` 为节点在外部网络中的网卡名；`routes` 为管理员配置的外部地址（单个地址写作 `/32`、`/128`）与白名单内子网，面板已按规范校验；`allow` 为允许经桥接访问的来源，由面板按成员身份（节点、持有地址与静态公钥的设备、网关属于本地区的宿主组）展开为当前的虚拟地址 `/32` 与宿主组地址段，按地址排序。成员地址变更、移出地区、撤销或删除时面板立即重新下发 |
| `region_info` | 地区显示信息（规范 §15.6 第 8 条，mesh-module.md `region_info`，内核能力 `mesh_region_info`）：只在 `kind = managed` 的网络项中出现，旧网络项一律不带。`{"code", "directory", "border_addresses"}`：`code` 为本网络的地区代码；`directory` 为全部已启用地区（含本地区）`[{"code", "subnet"}]`，按 `code` 字节序，`subnet` 为该地区虚拟子网的规范化 CIDR，本地区一项等于本网络虚拟网段，最多 256 项（超出时截断，本地区保留，记一条 slog 警告）；`border_addresses` 为本网络的边界节点（取法同 peers：本地区 home 且 boundary 的成员，以及其他地区边界节点在本网络的非 home 成员行）在本网络中的虚拟 IPv4，去重、排序、最多 64 个，不在本网络网段内的跳过，没有边界节点时为空数组。只用于显示，不改变路由、通告与访问控制。面板向每个 Agent 节点的地区网络项下发；Agent 只在本机内核列出 `mesh_region_info` 时交给内核，否则省略（内核拒绝未知字段），旧版 Agent 按字段白名单拼装网络项，不会转交。地区增删、启停、网段、边界节点与成员地址的变化经原有的变更通知重建各成员 |
| `takeover` | 部署层数据，由管理员在面板设置（后续阶段），仅用于第三方原程序；仓库中无默认值，为空时省略。面板不下发本方安装器的 `anixops-mesh`：Agent 在主机上发现 `/etc/systemd/system/anixops-mesh.service` 或 `/etc/init.d/anixops-mesh` 时，自行将其加入检测清单。检测只上报 `takeover_pending`；停止由部署工具在节点上执行 `anix-agent mesh takeover --service anixops-mesh.service --process anixops-mesh` 完成，Agent 绝不删除配置文件。 |

`address_allocations`（R29）为受管地区网络的可选诊断信息：`{subnet, valid_until, entries: [{address, allocated}]}`。只有内核声明 `mesh_address_allocations` 时才下发（Agent 用最新上报中的 `kernel_features`，无 Agent 设备用设备配置请求所声明的能力，缺省时取最新上报）。`subnet` 为本地区规范 IPv4 CIDR，`valid_until` 为 UTC Unix 秒，有效期至面板收到相关上报后最多 180 秒。每项为一个规范 IPv4 主机地址及布尔分配结果，最多 1,025 项，包括上报方当前分配地址及同一地区网段内至多 1,024 个已上报的对端。地区须已启用，最新状态须显示该网络正在运行，上报方的地址须与当前分配一致。旧网、本地网络、地址不一致、暂缓或过期状态不提供新证据。省略字段、空条目及过期证据均表示未知。分配结果仅用于地址诊断，不表示对端身份或授权。Control 通过原有的期望配置刷新与设备配置轮询下发。

旧网络项（迁移 0059，规范 §15.11.3）：担任旧网络桥接的节点，以及下发集合中的成员（迁移 0065，不转发：`subnets.advertise` 为空，归属地区网络项不追加旧网网段），`networks` 在其归属地区的网络项之后多一项旧网络，每个旧网络一项。字段只有 `id`、`name`、`kind`、`secret`、`secure_mode`、`cipher`、`address`、`role`、`listen`、`peers`、`subnets`，不含 `native_keys`、`routing`、`dns`、`host_groups`、`external_bridge`、`region_request`：

```json
{
  "id": "old",
  "name": "<现网网络名>",
  "kind": "legacy",
  "secret": "<现网网络密钥>",
  "secure_mode": false,
  "cipher": "aes-gcm",
  "address": "10.126.0.5/16",
  "role": "full",
  "listen": [{ "transport": "tcp", "port": 11011 }, { "transport": "udp", "port": 11011 }],
  "peers": [{ "server": "old.example.com", "port": 11010, "transport": "tcp" }, { "server": "b.example.com", "port": 11011, "transport": "tcp" }],
  "subnets": { "accept": [], "advertise": ["10.127.0.0/16", "10.150.0.0/16"] }
}
```

| 字段 | Control 的取值 |
|---|---|
| `id` / `name` | 旧网络代码（与地区代码互不相同）/ 现网网络名，原样 |
| `kind` | 固定 `legacy`，不下发 `native_keys` |
| `secret` / `secure_mode` / `cipher` | 管理员录入的现网值；密钥只在期望配置中出现，面板以封存形式保存 |
| `address` | 该节点在旧网络中的虚拟地址，带旧网络网段的前缀长度 |
| `role` | 固定 `full` |
| `listen` | 面板为每个旧网络指定的监听端口 `listen_port`（tcp 与 udp，1024–65535，各旧网络之间唯一，不等于地区网络端口 11010 与探测应答端口），与同节点的地区网络项不同，因此同一节点可同时运行两者，也可桥接多个旧网络；修改端口即重新下发 |
| `peers` | 管理员登记的接入地址（指向原版节点，端口保持登记值，不改写）加同一旧网络的其他桥接节点（端口为该旧网络的 `listen_port`） |
| `subnets.advertise` | 全部已启用地区的网段与宿主组地址范围；`accept` 为空 |

桥接节点归属地区网络项的 `subnets.advertise` 追加旧网络网段与登记的业务网段。旧网络的在线状态取自 `mesh.status`：`networks[]` 中 `id` 等于旧网络代码且 `running` 为真。Agent 将旧网络项与地区网络项放在同一次 `PUT /v1/mesh` 请求体中交给内核，`tag` 为 `mesh-<旧网代码>`；内核在 `networks[]` 中以该 `tag` 上报，Agent 上报前与地区网络项相同，把它换回 `id: <旧网代码>`。旧网络代码与地区代码互不相同，故该 `tag` 唯一。密钥无法解封时面板不下发该旧网络，也不下发本节点的其余组网项：整份组网配置暂缓（见下文「配置暂缓」），不是只丢掉这一项。桥接节点只能是 Linux 节点。节点平台的来源依次为：`mesh.status` 顶层的 `platform`（Agent #222）；节点加入时记录的系统（`v5_node.server_os`，形如 `linux/amd64`，取斜杠前的部分，只有代理节点有此记录）；都没有则为未知。上报缺省不再视为 linux。指定桥接：linux 允许；其他已知系统返回 400 `legacy_bridge_linux_only`；未知返回 400 `legacy_bridge_platform_unknown`（节点平台未知，须先以新版 Agent 上报或在加入时记录）。下发：已知非 Linux 的节点不下发它没有过的旧网项（地区网络项照常，也不通告旧网网段），旧网络 `warnings` 带 `legacy_bridge_platform_unsupported`；该节点已下发过旧网项（保存的期望配置中已有 `kind` 为 `legacy` 的该项）时保持原样继续下发，只告警：Agent 把配置中去掉的项记为退役，所以已下发的旧网项只能经迁出或下线撤下，绝不用空 `networks` 或去掉组网成员表示扣下。平台与加入记录都未知的桥接节点只告警 `legacy_bridge_platform_unknown`，照常下发。Agent 不按平台扣下 `kind=legacy` 项，因为被接管的非桥接节点同样会收到该项。

桥接节点在线的判定：最近一次上报新鲜（3 分钟内），且 `networks[]` 中该旧网络项（`id` 为旧网络代码）与该节点归属地区的网络项（`id` 为地区代码）的 `running` 都为真；只有旧网项运行、地区项未运行的节点不在线。

旧网跨网转发的配置编译预留了 `mesh.legacy_forwarding`，交付尚未启用。候选内容取自该节点已登记的桥接关系、已启用的归属地区和登记网段。每项含桥接记录标识、两个同次下发的内核标签及其稳定标识、两份按方向分开的规范网段列表和 SHA-256 摘要。跨仓库样例见 [`mesh-legacy-forwarding.json`](../../../contracts/agent/v1/mesh-legacy-forwarding.json)。格式容纳 IPv6，当前面板只从现有 IPv4 设置构建候选。摘要用于匹配同一项授权，需要内核另外确认实际转发。候选不会改变现有下发及无 Agent 设备的接口。

候选绑定校验以同次组装的两个最终网络项及当前成员分配为准，包括标识、角色、地址、网络设置和本方节点自身的密钥准入。宿主组总范围仅限定授权上界。精确查询使用启用地区的网段与已登记宿主组的实际网段，以及网关当前所属的地区。远区或宿主组的实际转发还需核对同次已应用配置及内核确认的路由归属。候选绑定和查询信息当前仅供 Control 内部使用，原有接口字段保持不变。

列表对每个旧网络给出 `bridge_alerts: [{code, region_id, region_code, online, total}]`：每个有指定桥接的地区一项，在线 0 台为 `legacy_bridge_missing`（严重），在线 1 台为 `legacy_bridge_insufficient`；没有指定桥接的已启用地区不告警；一台桥接都没指定时只有一项不带地区的 `legacy_bridge_missing`（`region_id` 为 null，`region_code` 为空，`online` 与 `total` 为 0）；指定了但都离线时只由各（旧网络，地区）对告警。`warnings` 只放旧网络级项：`secret_unavailable`、`bridge_address_conflict`（某桥接节点最近一次上报的该旧网络 `peers[].address` 中，有对端使用了本桥接节点自己的地址、同一桥接地址出现两次，或使用了未在线桥接节点的地址；上报无法区分对端身份，只比较地址，不拒绝保存）。

`dns`、`host_groups` 与 `external_bridge` 只在对应内核版本支持后生效（内核拒绝未知字段）：Agent 按本机内核版本省略内核尚不支持的部分（包括 `dns.resolver_address`；`external_bridge` 只交给列出 `mesh_external_bridge` 的内核），面板始终下发。`region_info` 同样始终下发，由 Agent 按内核是否列出 `mesh_region_info` 决定是否交给内核。

普通节点 `networks` 只有所属地区一项；边界节点在每个已启用地区各一项。任一地区、成员或边界节点变更时，Control 立即推送受影响节点的配置。

### 网络条目 `waypoint_relay`（途经点开关）

内核的节点层开关 `node.waypoint_relay`（networkcore `docs/protocols/intranet-mesh.md` §17.2.1 第 4 项、§17.2.4）按网络设置。配置成员 `mesh.networks[]` 的节点层字段是平铺的（与 `address`、`role`、`listen` 同级），所以 Control 在网络条目里下发 `waypoint_relay`，Agent 把它放进该网络的 `node`：

```json
{ "networks": [ { "id": "cn", "address": "10.150.0.5/24", "role": "full", "waypoint_relay": true, … } ] }
```

- 只下发 `true`，且只放在「至少一条会被下发的自定义路径以本成员为途经点（`via`）」的那个地区的网络条目上：路径起点在该地区，起点、终点与全部途经点都能在该地区解析出地址（只看面板侧能否解析；不下发的路径不算），途经点是完整节点（Agent 节点，或完整节点设备）。接入设备不能作途经点（创建路径时已拒绝）。
- 其他网络条目（含路径的起点、终点和与路径无关的节点）不带该键，不下发 `false`；内核默认关闭。路径被删除、改动或不再下发后，下次配置中该键消失，Agent 下发给内核的配置随之不再带它（恢复默认 `false`）。
- Agent 只在内核 `features` 列出 `mesh_paths` 且网络 `role` 不是 `access` 时把它交给内核（内核拒绝未知字段，接入端带它会被拒绝），否则省略并报告 `paths_unsupported`。
- 该开关的条件比 `routing.paths` 的下发条件略宽：它只看路径在面板侧能否解析，不看起点内核是否列出 `mesh_paths`。例如起点是无 Agent 的设备、其内核没有 `mesh_paths` 时，路径不会下发给起点，途经点的 `waypoint_relay` 仍会打开；起点是 Agent 节点而本机内核不支持路径时，Agent 把路径置空，Control 同样不知情。多开的开关只作用于管理员指定的途经点，不越权。
- 无 Agent 的完整节点设备：`GET /api/v5/mesh/device/config` 应答的网络条目带同一字段（该设备作为某条路径的途经点时，判断同上），且只在设备内核列出 `mesh_paths` 时出现。
- 路径的创建、修改、删除与成员移除都会推送所有组网成员节点的配置（含途经点），设备每分钟读取一次。

### 顶层 `region` 与 `region_request`（内核能力 `mesh_region_probe`、`mesh_region_request_state`）

配置成员 `mesh` 与 `networks` 同级带 `region`（networkcore `docs/protocols/intranet-mesh-appendix.md` D.9.1）：

```json
{
  "networks": [ … ],
  "region": {
    "current": "eu",
    "basis": "admin",
    "directory": { "version": 1, "preferred": null, "regions": [ { "code": "eu", "subnet": "10.152.0.0/16", "borders": [ { "name": "fra-1", "probe": "198.51.100.7:11013", "key": "<X25519 公钥 base64>" } ] } ] },
    "responder": { "listen": ["0.0.0.0:11013", "[::]:11013"] }
  }
}
```

- `current`：节点主地区的代码；该地区网络未下发（例如地区停用）时为 `null`，`basis` 同为 `null`。`basis`：`admin`（管理员加入或移动，也是没有记录时的取值）、`migration`（节点申请经批准迁入）、`latency`（按时延自动选区，见下）。主成员行的 `region_basis` 记录。
- `directory`：D.2.2 的目录对象，由 `internal/meshregion` 的 `BuildDirectory` 生成（设备经 `GET /api/v5/mesh/device/directory` 取同一份）。`preferred` 为组网设置中的默认偏好区域代码或 `null`。只列有边界节点且该节点最近一次 `mesh.status` 的 `region_probe.responder.public_key` 合规（44 字符标准 base64，32 字节，非全零）并有 IP 字面量地址的地区；节点没有这样的地区时 `regions` 为 `[]`。
- `responder`：只对边界节点（主成员行 `boundary`）下发，监听端口为组网设置的 `responder_port`（默认 11013）；其他节点为 `null`。
- 网络项带 `region_request`（D.7 第 3 条），只出现在主地区网络：`null`，或该节点最近一条地区变更为待处理（`state: "pending"`）、或被拒（`state: "rejected"`，`reject_reason` 为管理员备注）时的 `{ "id": "<变更编号>", "region": "<目标地区代码>", "state", "reason", "reject_reason" }`。批准、撤回，或之后管理员移动了节点，则为 `null`。只反映节点自己提出的申请，最近一条为管理员发起的变更、或目标地区已删除时也为 `null`。节点的申请、驳回与撤回都立即推送其配置。
- 面板始终下发这两项，Agent 按本机内核能力名单省略内核不接受的部分（`region` 只交给列出 `mesh_region_probe` 的内核，`region_request` 只交给列出 `mesh_region_request_state` 的内核），同 `dns`、`external_bridge`。
- **自动选区的节点**：管理员以「自动地区」加入的节点（`POST /api/v4/kernel/mesh/auto-members {"node":"proxy-<id>"}`，`GET` 列出，`DELETE .../{id}` 取消）在选定地区前的配置为 `{"networks": [], "region": {"current": null, "basis": null, "directory": …, "responder": null}}`。节点测量目录后在 `mesh.status` 带 `region_probe.regions`（第 3 节）；其中至少一个已启用地区有时延时，面板按 D.5 选区：已启用且有时延的地区得分取时延，默认偏好区域取时延的 0.8 倍，最小者胜，得分相同依次按地区 `sort`、`id`。节点按 AddNode 的方式获得该地区服务器段的固定地址（非边界），`basis` 为 `latency`，配置随即推送。已入网的节点不重新选区；管理员直接把该节点加入某地区则取代等待。

## 3. 上报：`mesh.status`

`PackageReport`：`plugin_id` `mesh`，`kind` `mesh.status`，`version` `v1`，每 60 秒一次，变化时立即上报。

```json
{
  "instance_id": "2f6d7c1e-0b8a-4c55-9e0e-6a1f3b9d2c10",
  "networks": [
    {
      "id": "cn",
      "running": true,
      "error": "",
      "static_key": "<本机在该网络的静态公钥>",
      "address": "10.150.0.5/16",
      "forward_secrecy": true,
      "peers": [{ "address": "10.150.0.1", "subnets": [], "via": [], "hops": 1, "latency_ms": 12, "forward_secrecy": true }],
      "rejected_advertisements": 0,
      "overlaps": [],
      "alerts": [{ "code": "address_conflict", "address": "10.150.0.9", "peer": "", "detail": "" }],
      "externalBridge": { "allowDigest": "<SHA-256>", "routesDigest": "<SHA-256>", "allowCount": 2, "appliedAt": "2026-11-25T21:00:00Z" }
    }
  ],
  "takeover": { "found": false, "stopped": [], "error": "" }
}
```

地区代码与旧网络代码都不得以 `legacy-local` 开头（创建与修改均校验）。

本地保留的旧网（Agent 保留本机安装器配置、面板未下发的网络）：Agent 在 `networks[]` 中以同样的形态上报，`id` 为 `legacy-local`（与面板下发的 id 冲突时依次为 `legacy-local-2`、`legacy-local-3`…），无 `kind`，`running`、`address`、`peers` 为实际状态，`alerts` 含 `legacy_network_unmanaged`。面板识别规则：`id` 不在面板为该节点实际下发的网络之中（已启用地区的代码，以及其归属地区已启用的桥接节点所桥接的旧网络代码；停用地区的不算），且匹配 `^legacy-local(-[0-9]+)?$`；其他未知 `id` 仍按原方式处理。此类条目不触发校验错误，不计入地区统计、旧网络的 `bridges_by_region` 与桥接在线数，也不影响节点状态与告警徽标；成员视图以 `local_legacy: [{id, name, running, address, alerts, refused}]` 列出，并以 `delivered_ids`（面板实际下发给该节点的网络 `id`，已排序）供界面判断（`id` 不在其中且匹配上式才算本地保留项）（只在归属地区成员行，不含密钥，上报中本无密钥）。面板下发同名项后 Agent 改用面板项，`id` 变为面板的 `id`，告警随之消失，面板无需处理。

`legacy_network_unmanaged` 出现在三类条目上，`alerts[].reason` 为可选的机读子码（Agent #222 起上报）。面板只按 `reason` 分类，不解析 `detail`（规范 core #473、#474），`detail` 只用于显示；缺少 `reason` 或 `reason` 未知时，面板网络项上的该告警按成员警告 `local_legacy_unmanaged`（本机旧网络未受管，原因未知）处理，不再当作「配置读不出来」：

| 条目 | `reason` | `detail` | 面板的处理 |
|---|---|---|---|
| 面板下发的网络项 | `config_permission` | `the local legacy configuration cannot be read by the Agent; run anix-agent mesh takeover as root` | 成员警告 `local_legacy_config_unreadable` |
| 面板下发的网络项 | `config_invalid` | `the local legacy configuration is invalid; the legacy network is not kept` | 同上 |
| 面板下发的网络项 | `config_io` | `the local legacy configuration could not be read; retrying` | 同上 |
| 被扣下的面板网络项（与本机保留的网络同名，不交给内核） | `name_taken` | `a local legacy network has this name; the panel's network is not applied` | 成员警告 `local_legacy_name_taken`（危险徽标） |
| 被扣下的面板网络项（与本机保留旧网的监听端口冲突，Agent 暂缓，Agent #223） | `port_conflict` | 端口号，如 `11010` | 成员警告 `local_legacy_port_conflict`（危险徽标，文案带端口，不显示 takeover 提示）；告警在面板网络 `id` 上，应改用过渡端口或修改冲突端口 |
| 面板下发的网络项 | 缺省或未知 | 任意 | 成员警告 `local_legacy_unmanaged` |
| 本地保留项 | `kernel_refused` | 任意（Agent 为 `the kernel refused the kept local legacy network; it is not applied`） | 该项 `refused` 为真，界面显示「内核拒收，未应用」；缺少 `reason` 时不判为拒收 |
| 本地保留项 | `kept` | `<name>`（Agent #222 起 `detail` 只是现网网络名） | 仅提示；不从 `detail` 取名，上报项没有 `name` 时界面不显示名称 |

本地保留项可带可选的 `name`（现网网络名，运维录入旧网络时必须一致），面板只取这个字段，没有则不显示名称；任何告警的 `detail` 都不解析，也不再识别旧长句。面板对面板下发的网络项上的该告警不作为告警徽标，而是成员警告，成员视图的 `delivered_ids` 与 `local_legacy[].{name, refused}` 见上；`detail` 在界面上作为悬停提示。

- `static_key`：本机内核在该网络的静态公钥（内核 `GET /v1/mesh` 的 `static_keys`，按网络名对应），格式同第 2 节 `native_keys`。Control 只采信 Agent 通道的值：新值或变化的值写入该节点在该地区的成员记录并列入 `native_keys`；格式不合规的值、已属于设备或其他节点的值不采用，地区列表中该节点标出「公钥与其他成员重复」（此前已存在的重复同样标出）。
- `alerts.code`：`peer_not_native`（拒绝未准入节点，`peer` 为对端节点 ID；内核失败原因同名，Agent 也可原样放在网络的 `failure.code`，界面一并显示）、`native_keys_pending`（等待准入清单：清单为空或不含本机公钥，内核暂缓该网络，`detail` 为 `empty` 或 `self_missing`；同样可放在 `failure.code`。未运行的网络都因此暂缓时，节点状态显示「暂缓」而非「未运行」）、`native_keys_unsupported`（本机内核不支持准入清单，Agent 扣下该网络不交给内核；内核降级重启后也会出现）、`invalid_kind`（网络 `kind` 既不是 `managed` 也不是 `legacy`，区分大小写，Agent 扣下该网络，其他网络照常运行）、`address_conflict`（地址冲突）、`address_unmanaged`（地址未受管，R29）、`unsupported`（内核无组网功能）、`start_refused`（内核按 R12 拒绝启动）、`takeover_pending`（现有组网程序仍在运行，等待接管）、`external_bridge_unsupported`（本机内核不支持外部网络桥接，Agent 扣下 `external_bridge`）、`external_bridge_apply_failed`（桥接配置未能生效）、`external_bridge_ipv6_forwarding_off`（未开启 IPv6 转发）、`external_bridge_lock_held`（本机已有其他进程持有桥接锁，本节点不声明 `mesh_external_bridge`，规范 #359；持锁进程可能是挂起但规则仍生效的旧实例，带此告警时该网络的地址保留一律不释放，同 `external_bridge_downgrade_residue`）、`external_bridge_downgrade_residue`（降级到不支持桥接的内核后旧桥接规则可能残留，须清理后删除记录文件；带此告警时该网络的地址保留一律不释放）、`paths_unsupported`（本机内核不支持自定义路径，`features` 不含 `mesh_paths`：Agent 以空的 `routing.paths` 下发、`routing` 其余部分不变，只对 `paths` 非空且未被扣下的网络上报）、`unencrypted_refused`（内核 0.4.1 起：已丢弃对端的未加密流量，`detail` 为对端底层地址；没有邻居时同一情形为网络的 `failure.code`，`failure.detail` 同）、`handshake_refused`（内核 0.4.1 起新增的失败原因：与对端的握手未完成，对端关闭连接或无应答，本机看不到原因，`detail` 为对端底层地址）、`secret_mismatch` 与 `security_mismatch`（内核 0.4.1 起 `detail` 也为对端底层地址；分别为网络名称或密钥、加密模式与该对端不一致）。`detail` 形如「地址:端口」，IPv6 为「[地址]:端口」。这四个代码按代码加 `detail` 去重，带 `detail` 时界面显示对端地址，缺少时用不含地址的标签；其余代码不论 `detail` 只显示一次；面板不提供放宽或关闭加密的操作。界面对未知代码原样显示。
- Control 校验载荷为带 `networks` 数组的 JSON 对象，保存每个节点最新一份（`v5_mesh_status`）。
- `features`：顶层，字符串数组，Agent 自身的功能名单（目前有 `mesh_legacy_keep`，Agent 保留本机旧网，仅 Linux；`mesh_hold`，Agent 认组网成员的 `hold`，所有平台），不含内核能力。Agent #224 之前的 Agent 不区分来源，把内核能力名单（内核 `GET /v1/status` 的 `features`，如 `mesh_external_bridge`）与自有功能放在这一数组；面板因此维护 Agent 自有功能名单，读取内核能力时在没有 `kernel_features` 的上报中先剔除这些名字，只上报 `mesh_legacy_keep` 或 `mesh_hold` 的桥接节点不会被误判为 `bridge_unsupported`。至多读取 64 项。
- `kernel_features`：顶层，字符串数组，可省（Agent #224 起上报）：内核 `mesh` 与 `mesh_*` 能力名，与 Agent 自有的 `features` 分开。出现该键时面板以它为内核能力集（至多 64 项），不再从 `features` 推断，桥接 `mesh_external_bridge` 的判断据此作出；没有该键（旧 Agent，或设备）时按上一条的旧方式从 `features` 剔除 Agent 自有名字得出。出现但为空数组表示读不到内核状态，按内核能力未知处理：不据此给出 `bridge_unsupported` 警告，与没有任何内核能力上报时相同。
- `platform`：顶层，字符串，Agent 的 `runtime.GOOS`（`linux`、`windows`、`darwin` 等，Agent #222 起上报）。缺省或为空表示未上报（不再视为 `linux`），此时取节点加入时记录的系统，都没有则平台未知。面板据此拒绝非 Linux 的旧网络桥接节点（400，`legacy_bridge_linux_only`）与平台未知的节点（400，`legacy_bridge_platform_unknown`）；已是桥接的节点之后上报非 linux 时，旧网络的 `warnings` 带 `legacy_bridge_platform_unsupported`，平台未知时带 `legacy_bridge_platform_unknown`（下发规则见第 2 节）。
- `region_probe`（D.9.2）：顶层，`null` 或对象，随载荷原样保存。面板读取其中的 `responder.public_key`（边界节点的探测应答器公钥，生成目录）、`regions`（`[{"region": "<代码>", "rtt_ms": <毫秒>}]`，为等待选区的节点选区；`rtt_ms` 须为 0–600000 的有限数，其他项忽略，至多读取 64 项）和 `suggestion`（`null` 或 `{region, current_median_ms, suggested_median_ms, since}`，即迁区建议）。成员列表的 `region_suggestion` 为解析后的 `suggestion`（不合规为 `null`），仅作提示。
- `instance_id`：内核的节点实例 ID（组网状态快照的 `self.id`，首次启动时生成，重启与升级不变），1–64 个字母、数字或连字符，首字符为字母或数字，不合规时按未上报处理。宿主组网关的实例 ID 新增或变化时，Control 立即推送该地区节点的配置。
- `externalBridge`：桥接节点内核**已生效**的桥接配置摘要，按内核状态（networkcore `docs/architecture/mesh-status.md`，规范 #339）原样转述，三态：对象为已生效的配置；`null` 表示确知该网络未运行桥接；不带该项表示状态未知（下发失败或读不到内核状态，内核可能仍按旧名单桥接）。`allowDigest` 的算法：`allow` 各条目写成 CIDR 文本（IPv4 点分十进制，IPv6 按 RFC 5952 小写压缩，单个地址也带前缀长度），去重后按字节序排序，以 `\n` 连接（末尾无换行），取 SHA-256 小写十六进制；测试向量以规范 mesh-status.md 的「externalBridge 摘要测试向量」表为准（面板测试逐项校验），例如空名单为 `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`，`10.150.0.2/32`、`10.127.0.0/24`、`fd7a:115c:a1e0::5/128`、`10.150.0.128/32` 为 `c2125301582f23d00252ec7ea3ae881359c66f9333fcae94ba95c64931257366`（排序为 `10.127.0.0/24`、`10.150.0.128/32`、`10.150.0.2/32`、`fd7a:115c:a1e0::5/128`）。规范 §15.12 第 4 条要求地址回收后先撤名单再分配：某地址或宿主组地址段从桥接节点的名单中移出后，面板把它记为「待桥接确认」，不再分配给其他成员或宿主组，直到该节点上报的 `allowDigest` 等于面板对当前下发名单算出的摘要、`appliedAt` 晚于移出时刻，且当前名单不含它；节点未运行桥接时（无论是否仍应桥接），以移出之后收到的、该网络 `externalBridge` 为 `null` 的上报为准；不带该项但该网络带告警 `external_bridge_unsupported`（Agent 从不向该内核下发桥接）视同 `null`；该网络带告警 `external_bridge_downgrade_residue`（降级到不支持桥接的内核，旧桥接规则可能残留，规范 §15.12 第 9 条）或 `external_bridge_lock_held`（本机其他进程持有桥接锁，持锁者可能是挂起但规则仍生效的旧实例，规范复核 Z2）时一律视为状态未知，不论是否同时为 `null` 或带 `external_bridge_unsupported`，均不释放；不带该项或该网络不在上报中视为状态未知，不释放。以上条件须由移出之后收到的连续两次上报同时满足才释放，迟到或乱序的单次上报不能单独释放；观测时间早于已保存上报、且按面板接收时间在其后 2 分钟内到达的 `mesh.status` 整份丢弃并记警告日志（同一节点多条连接并发上报时按观测时间取最新）；超过 2 分钟视为节点时钟回拨，照常接收。桥接节点离线未确认期间一直保留，桥接列表标出 `bridge_unconfirmed` 并列出这些地址。设备地址池已满且唯一可回收的闲置地址在桥接名单中时，面板先从原设备收回该地址（本次分配回 `pool_full`），待桥接节点确认后再分配；同一时间每个地区只收回一个。节点离开该地区时，为它保留的地址随之释放（其静态公钥同时移出准入清单）。
- `networks[].paths[]`：内核对自定义路径的状态，Agent 原样透传、不解释。条目 `id` 为 `peer:<目标地址>` 或 `subnet:<CIDR>`，`state`（`active`、`first_hop_only`、`fallback`、`pending`）、`reason`、`unreachable` 由管理界面显示。
- 「控制面失联」由 Control 按最后接收时间判断（超过 3 分钟），Agent 不上报。

- Control 接受组网成员节点与等待选区的节点的上报。不在任何地区、也不在等待选区的节点（Agent #223 起，协商了 `mesh.v1` 的节点都会每分钟上报一次）可上报空的 `networks`，顶层带 `platform` 与 `features`：面板接受，只保存这两项（仍在 `v5_mesh_status`，载荷仅 `networks: []`、`platform`、`features`），不当作成员状态，不生成成员视图，不释放桥接地址保留，不记告警日志；该节点此后被指定为旧网络桥接时，按已保存的 `platform` 校验。这类节点上报非空的 `networks` 时仍按 `not_assigned` 拒绝。空 `networks` 或没有成员的快照从不表示任何网络状态：桥接保留的释放要求成员上报中有该网络的桥接摘要，缺少该网络不释放。
- `peers[].address`：落在某地区设备地址池中的地址视为在用，Control 据此刷新该设备的「最近使用」时间（R29：连续 30 天未使用才可回收）。
- 面板按地区代码核对已启用地区中正在运行的网络项。成员及已入网设备近 3 分钟收到的状态里，地区网段内的有效对端 IPv4 若没有该地区的成员或设备分配记录，成员或设备列表返回 `warnings` 中的 `address_unmanaged` 及去重后的 `unmanaged_peer_addresses`。边界节点的地址分地区返回。暂缓、不运行、旧网、本地保留网和区外地址缺少用于这项判断的依据。面板保留原始 `status`，按读取时的分配记录判断，告警不触发地址变更。
- 地区网段的最后一个可用地址是该地区的固定解析地址（规范 §15.9.2 第 8 条），面板不把它分配给任何成员或设备，并以 `dns.resolver_address` 下发给本地区的节点与设备；节点不自行推算。过渡：该地址仍被保留之前分配的设备占用时，面板暂不下发，地区列表标记 `resolver_address_held`，设备标记 `reserved_address`；设备换址或离开地区后，各节点随配置更新收到该地址。

## 4. 无 Agent 设备（R31）

未安装 Agent 的设备（无 Agent 节点的安装命令、手机与个人电脑的客户端）经 HTTP 接入，不走 Agent Control 流。功能 `mesh` 关闭时以下接口一律回 404 `feature_disabled`；接口按来源地址限流。

1. 管理员在 节点 → 组网 → 设备 签发一次性接入凭证（`mse_` 开头）：
   - 新设备：指定主机名（一个 DNS 标签）、地区（可不指定，由设备上报的时延决定，面板无法核实）与有效期（1 至 168 小时，默认 24）；
   - 重新接入已有设备：指定设备（`device_id`），沿用其主机名、地区、角色与地址。
   - 偏好区域 `preferred_region`（D.5，地区代码，可省）：凭据未指定地区时，该地区的时延按 0.8 倍计分；省略时取组网设置中的默认偏好区域，都没有则不打折。已指定 `region_id` 或 `device_id` 时给出它回 400，代码不存在回 400。
   - 角色 `role`：`access`（默认，接入端）或 `full`（完整节点，适用于路由器与服务器，须指定地区）。完整节点使用服务器段中的固定地址 `address`（签发时指定，或留空在接入时取最低可用地址）。
   凭证只显示一次，Control 只保存其 SHA-256。已使用的凭证不可撤回，保留为该设备的接入记录。
2. 设备以凭证接入：

   ```
   POST /api/v5/mesh/device/enroll
   {"token":"mse_…","device_key":"<设备身份密钥，16 至 128 位 base64 字符>","latencies":{"cn":35.2,"eu":180},"static_key":"<可选，静态公钥>"}
   → 201 {"data":{"device_id":5,"device_token":"msd_…","config":{"networks":[…]}}}
   ```

   - `device_key`：设备应持久保存。`device_key` 只是标识，不证明持有：新设备凭证遇到已登记的 `device_key` 回 409 `mesh_conflict`。重新接入须使用为该设备签发的凭证；设备已登记密钥时须与之一致（否则 401），未登记时以本次密钥登记。重新接入后旧设备令牌失效。
   - `static_key`：可选，设备在所在地区网络的静态公钥（格式同第 2 节 `native_keys`，不合规回 400）。设备通常在取得配置后才有该网络的公钥，此时省略，由接入后首次上报提交（第 3 项）。为已有设备签发的凭证重新接入时，以本次提交的值替换原值（省略则清空，待首次上报）：更换公钥只能经重新接入。凭证首次使用后 10 分钟内的重试视同同一次接入：设备尚无公钥时登记本次的值，已有不同的公钥回 409。
   - `features`：可选，本机内核的能力名单（同下文读取配置），决定应答中的配置；省略时应答中没有地区网络。
   - `latencies`：设备到各地区的往返时延（毫秒，按地区代码，至多 64 项），凭证未指定地区时取已启用地区中得分最低者：得分为时延，偏好区域为时延的 0.8 倍，得分相同依次按地区 `sort`、`id`（D.5）；没有任何已启用地区有时延回 400。设备的 `basis`（见下）为 `latency`，凭证指定地区的为 `credential`。
   - 凭证使用一次即作废，并发请求只有一个成功。接入应答丢失时，同一凭证与同一 `device_key` 在首次使用后 10 分钟内可再次接入，得到新令牌，此前的令牌失效。
   - 请求体不超过 16 KiB（否则 413）。凭证未知、已使用或已过期回 401 `unauthorized`。
3. 此后以 `Authorization: Bearer <device_token>` 调用：
   - `GET /api/v5/mesh/device/config`：回 `{"data":{"networks":[…]}}`，只含本设备的成员信息，字段固定为：`id`、`name`、`kind`、`native_keys`、`secret`、`secure_mode`、`cipher`、`address`、`role`、`listen`、`peers`（该地区的边界节点）、`subnets`、`routing`、`dns`（第 2 节），以及按能力门控的 `region_request`、`region_info`。设备拒绝其他字段，面板不经此接口下发任何指令。配置按设备内核的能力名单（本机内核 `GET /v1/status` 的 `features`，规范 mesh-status.md）下发：请求带查询参数 `features`（逗号分隔）时以之为准，否则取设备最近一次上报的顶层 `features`；接入请求体中的 `features` 只决定接入应答中的配置，不保存（内核升级或回退后会过时）。未列出 `mesh_native_keys` 时不下发任何地区网络（`networks` 为空）：地区网络只接纳清单中的公钥，内核不处理 `kind` 与 `native_keys` 就不做准入；设备列表按最近一次上报标记「未上报准入能力」（`native_keys_unsupported`），读取配置时的查询参数不计入。未列出 `mesh_dns` 时不下发 `dns` 节；未列出 `mesh_resolver_address` 时 `dns` 中不含 `resolver_address`；列出 `mesh_region_info` 时网络项带 `region_info`（第 2 节），未列出时不出现该键。查询参数 `features` 至多 4 KiB、64 项，接入请求体中的 `features` 至多 64 项，超出回 400。设备应在接入请求（`features`）与每次读取配置时都带上能力名单。列出 `mesh_region_probe` 时，应答 `data`（接入应答为 `data.config`）与 `networks` 同级带 `region`：`{"current": "<地区代码>", "basis": "latency|credential|admin|migration", "directory": <目录>, "responder": null}`（地区停用、没有下发网络时 `current` 与 `basis` 为 `null`；`directory.preferred` 为组网设置的默认偏好区域）；列出 `mesh_region_request_state` 时，网络项带 `region_request`（`null`，或 `{id, region, state: pending|rejected, reason, reject_reason}`，同第 2 节）。两项都按能力名单精确门控，未列出时不出现（设备拒绝未知字段）。接入端：`role` 为 `access`，`listen` 与 `subnets` 为空，地址取自设备地址池。完整节点：`role` 为 `full`，`listen` 为 TCP 与 UDP 11010，地址为服务器段中的固定地址，`subnets.advertise` 为管理员确认的局域网网段（`PUT /api/v4/kernel/mesh/devices/{id}/subnets`），`subnets.accept` 为空。地区停用时 `networks` 为空，设备应停止该网络。设备每分钟读取一次。
   - `POST /api/v5/mesh/device/report`：请求体即第 3 节 `mesh.status` 载荷，另加顶层 `features`（字符串数组，本机内核的能力名单，可省；不超过 256 KiB；`peers[].latency_ms` 为 0 至 600000 的数值或 `null`，每个网络至多 1024 个对端；顶层 `region_probe` 可省，为 `null` 或对象，其 `suggestion` 为 `null` 或 `{region, current_median_ms, suggested_median_ms, since}`——地区代码、非负整数毫秒与 RFC 3339 时间，不合规回 400；其他未知顶层字段保留不拒绝），成功回 204，不带任何指令。设备尚无静态公钥时，取上报中 `id` 为所在地区代码的网络的 `static_key` 登记，并推送该地区节点的配置；已登记后上报不同的值不予采用，设备列表标出「公钥不一致」，尚未登记的已接入设备标出「未登记公钥」。只有当前有效的设备令牌发出的上报才能登记（重新接入或吊销后，旧令牌在途的上报不予采用）；已属于成员或其他设备的公钥不予登记，标出「公钥与其他成员重复」，接入时提交这样的公钥回 409。设备经批准迁往其他地区时清空公钥（网络名改变，内核为新网络生成新公钥），由迁移后的首次上报重新登记。最近一次上报超过 3 分钟，或接入后从未上报且超过 3 分钟未读取配置，显示为「控制面失联」。
   - `GET /api/v5/mesh/device/directory`（D.2.1）：`Authorization: Bearer` 为入网凭据（`mse_`，有效即未过期、未撤回，且未使用或在首次使用后 10 分钟内；读取不消耗凭据、不写库）或设备令牌（`msd_`），回 `{"data": <目录>}`（第 2 节）；其他情况回 401。`preferred` 为凭据的偏好区域，否则为默认偏好区域，设备令牌取默认。限流与功能门控同其他设备接口。
   - `POST /api/v5/mesh/device/region-change`：`{"region":"eu","reason":"可选，至多 500 字"}`，请求体不超过 16 KiB，申请迁移到其他地区，回 201；管理员在「地区变更」中批准后设备获得新地区的地址，下次读取配置即生效。每台设备同时至多一个待审批申请。
   - `DELETE /api/v5/mesh/device/region-change`（D.7 第 2 条）：撤回本设备自己提出的待审批地区变更申请（管理员发起的移动不受影响）（记为 `withdrawn`，保留在管理员的地区变更历史），并清除仍显示的被拒申请，使 `region_request` 为 `null`；没有申请时也回 204。
   - `POST /api/v5/mesh/device/subnet-request`（R35，仅完整节点）：`{"cidrs":["192.168.1.0/24"]}`，请求体不超过 16 KiB，申请通告本机局域网网段，回 202（无应答体）。`cidrs` 为私有 IPv4 网段，主机位须为 0，至多 16 项，不合规回 400 `invalid_request`；空数组撤回待审批申请；接入端回 409 `mesh_conflict`。每台设备同时至多一个待审批申请，新申请替换旧申请。管理员在设备详情中批准（`POST /api/v4/kernel/mesh/devices/{id}/subnet-request/approve`，请求体 `{"subnets":[…]}` 须与当前申请一致，否则 409）后，申请的网段替换已确认网段，检查同 `PUT …/subnets`（与地区、主机组总网段、保留网段、其他完整节点或外部网络桥接重叠回 409），设备下次读取配置即生效；驳回（`DELETE /api/v4/kernel/mesh/devices/{id}/subnet-request`）保留原已确认网段。不提供查询申请状态的接口，设备以读取到的 `subnets.advertise` 为准。
   - `POST /api/v5/mesh/device/address-reassignment`（R29，仅接入设备）：成功读取配置时，`AnixOps-Mesh-Address-Reassignment: 1` 应答头表示支持此请求，不改动配置 JSON。受管接入设备确认自己的池地址冲突后，提交 `{"region":"cn","address":"10.150.0.128"}`。Control 从设备令牌识别请求方，只在请求的地区与当前分配吻合时为该设备换址。成功或该设备已换址时回 204，设备重新读取配置。固定地址不自动换址。池满或短时间内重复换址回 409，保持当前分配；换址不会回收其他设备的租约。原地址保留 15 分钟，外部桥接名单尚未确认撤回时继续保留。
   - 令牌被吊销或设备被删除后回 401；重新接入需为该设备签发新凭证。
4. 吊销与删除使设备的静态公钥移出 `native_keys`（吊销同时释放该公钥，重新接入时重新提交），Control 立即推送该地区节点的配置，各节点随即关闭并拒绝该设备的会话；删除后其地址可能分给其他设备。设备仍持有地区网络密钥，但地区网络只接纳清单中的公钥；如仍需更换网络密钥，在地区列表中「更换网络密钥」（`POST /api/v4/kernel/mesh/regions/{id}/rotate-secret`）：新密钥立即推送到该地区全部节点，设备在下次读取配置时获得，期间该地区连接短暂中断。
5. 读取配置或上报都记为设备地址的使用（最近通信时间每分钟、地址使用时间每小时至多写入一次）；连续 30 天未使用的地址可回收给其他设备，设备再次读取配置时重新分配。完整节点的固定地址不回收。

## 5. 上报：`mesh.region_request`

节点所有者在节点上申请迁往另一地区（R24，内核命令 `mesh_request_region`）时，Agent 发送 `PackageReport`：`plugin_id` `mesh`，`kind` `mesh.region_request`，`version` `v1`，协商规则同 `mesh.status`。

```json
{ "region": "eu", "reason": "节点已迁至法兰克福" }
```

- `region` 为目标地区代码，`reason` 最多 500 个字符，可省略。
- Control 以上报会话的节点身份记录一条来源为 `member` 的待处理申请，节点只能为自己申请。目标地区不存在、已是当前地区、节点不在组网中或已有待处理申请时按 `bad_payload` 拒绝。
- 载荷 `{ "withdraw": true }`（D.7 第 2 条）只撤回本节点自己提出的待审批申请（管理员发起的移动不受影响），并清除仍显示的被拒申请（记为 `withdrawn`）；没有申请时按成功处理，不拒绝。节点的申请、驳回与撤回都立即推送其配置，`region_request` 随之变化（第 2 节）。
- 不回执；网络管理者在面板批准后，节点经配置推送获得新地区的网络与地址，拒绝时配置不变。

## 6. 不在本约定内

Agent 节点不使用一次性接入凭证，直接以 mTLS 身份取得配置。接管设置（`takeover`）的面板入口、转发节点加入组网在后续阶段另行约定。

## 配置暂缓

规范 §15.11.3：节点应得的任一组网项（地区网络或旧网络）的密钥无法解封或无法生成时，面板暂缓该节点的整份组网配置，不丢弃单项。原因：Agent 把配置中消失的旧网络项记为已退役且不再恢复；空的 `networks` 会让 Agent 退役全部已下发的旧网络名，没有 `mesh` 成员的快照会让 Agent 停止所有网络。所以暂缓的唯一安全形式是不发新快照：

- 构建期望配置时返回错误（`meshregion.ErrConfigHeld`），不保存新行，已保存的行（修订号、哈希、文档）原样保留，也不推送；日志只含地区或旧网络代码与节点，不含密钥。
- 推送时（`kernelnodeops.DeliveredDocument`）任一引用无法解封，不发送快照，不发送缺项的部分文档；该文档按未应用处理。
- 列表：地区（旧网络）带 `secret_unavailable`，受影响节点的成员警告为 `mesh_config_held`（中文「组网配置暂缓下发：密钥无法解封」，英文 "Mesh configuration held: a network key cannot be unsealed"）。密钥恢复后下一次构建照常保存并推送。

### 只暂缓组网部分（`mesh_hold`）

上报的 `features` 含 `mesh_hold`（Agent 自有功能，所有平台）的节点，组网密钥无法解封时只暂缓组网部分：

- 成员 `mesh` 下发为 `{"hold": true, "region": {...}}`，`region` 对象照常（家庭地区、目录、探测应答），**不带 `networks`**（Agent 在 `hold` 为真时忽略 `networks`，保留当前组网状态，不撤下任何项）。其余成员（协议、用户、出口路由、QoS、临时代理、中继路由等）照常构建并推送，期望配置行照常更新，哈希按实际下发的字节计算（保存的文档里没有引用，下发字节等于保存字节）。
- `hold` 只发给上报了 `mesh_hold` 的节点。旧版 Agent 不认识该标志，会按没有网络项处理而撤下全部网络，所以未上报 `mesh_hold`（含尚无上报）的节点仍整份暂缓：不保存新行，不推送。
- Agent 暂缓期间在 `mesh.status` 顶层上报 `held: true`；界面成员警告 `mesh_held`（「组网配置暂缓中」，英文 "Mesh configuration on hold"）。密钥恢复后的下一次构建恢复正常的 `networks`，不再带 `hold`。
- 设备（无 Agent）读取配置时密钥无法解封，面板答 503 与错误码 `mesh_config_held`（消息不含密钥），绝不答空 `networks`，也绝不答 401：设备把 401 当作令牌被拒并停网，把其他非 200 当作读取失败并保留上一份配置、稍后重试。

### 过渡端口与本地旧网登记的扣下（面板 PR-G2）

- 过渡端口：旧网来自本机的节点，其地区网络项 `listen` 端口为设置 `transition_port`（缺省 11012），指向它的其他节点的 `peers` 同用该端口；判断依据与回切条件见 [README.md](README.md)。
- 等待成员：已登记本地旧网、但面板从未收到 `features` 的节点，只得到 `{"networks": [], "region": {…}}`（与等待分配的节点相同的形态）。空 `networks` 会使 Agent 撤下它已下发的全部网络，所以已有 `mesh` 段的节点永不收到它。
- 扣下：节点有未录入的登记名称且未上报 `mesh_legacy_keep` 时，期望配置的 `mesh` 段保持与已保存的逐字节一致，不重建、不发空 `networks`、不去掉成员（成员缺失时 Agent 会停掉全部网络，包括本机保留的 `legacy-local`）；其他段照常更新。已保存配置没有 `mesh` 段则同样不加。这与 `mesh_hold` 的 `hold` 成员互不相干。
