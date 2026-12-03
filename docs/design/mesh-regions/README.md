# 组网：地区、地址分配与入网凭据需求

状态：需求已确认（2026-11-25）。第一阶段已实现：地区（默认四个，迁移 0045）、服务器段固定地址、边界节点、节点配置下发与状态展示（`internal/meshregion`，门控功能 `mesh`，发布版默认关闭；与 Agent 的接口见 [agent-contract.md](agent-contract.md)）。第二阶段已实现（迁移 0046）：设备地址池与 30 天回收、宿主组与设备命名、内网域名列表（重名全部列出并标记）、地区变更申请与审批、组网设置（域名后缀、宿主组地址范围、保留网段），均在「节点 → 组网」的分区中。入网凭据与无 Agent 设备的配置读取、只读上报和地区变更申请已实现（迁移 0047，接口见 [agent-contract.md](agent-contract.md) 第 4 节）。域名列表与宿主组已下发到节点配置（`dns`、`host_groups`，见 [agent-contract.md](agent-contract.md) 第 2 节）。无 Agent 的完整节点（R32：固定地址、经管理员确认后通告局域网网段）已实现（迁移 0048）。编号沿用项目需求表（R1–R34）。组网模块在内核中实现；本页是面板负责的部分。地区控制面中继与发布文件缓存（R33、R34）由单独的 PR 承载。

## 地区定义（R18、R20、R24、R27）

- 管理员在面板定义地区及各地区的边界节点；默认四个地区：中国大陆、亚太（日本、香港、台湾等不拆分）、欧洲、北美，可增删。
- 每个地区是独立网络，虚拟网段互不重叠；每个地区至少两台边界节点。
- 节点首次入网按延迟自动归属地区；之后的地区变更由节点所有者申请、网络管理者在面板批准后迁移（管理者也可直接发起），迁移会改变节点虚拟地址。
- 地区网络强制启用前向保密（R30）。

## 地址分配（R29）

- 每个地区的虚拟网段划分为服务器段与设备地址池，前缀长度相同。
- 服务器、边界节点、宿主组网关等基础节点使用固定地址，由管理员或 Agent 分配并绑定节点身份。
- 手机和个人电脑由面板从设备地址池分配，按设备身份保持不变，30 天未使用才回收；设备先拿到地址再入网。
- 宿主组使用地区虚拟网段之外的组地址段（R21）。

## 入网凭据与只读上报（R31）

- 面板为节点签发一次性入网凭据（Agent 节点经 Agent 下发，无 Agent 节点经安装命令使用）。
- 受管网络只接纳本平台的内核：Agent 节点、本平台客户端、无 Agent 安装程序与路由器软件包。第三方实现的节点（原版节点）不直接加入受管网络，面板不为其签发凭据或导出配置；迁移期间它们留在旧网络，经本平台节点桥接过渡（R30，2026-11-25 用户决定）。地区网络配置为 `kind: managed`，并带准入清单 `native_keys`：成员节点的静态公钥由 Agent 上报，无 Agent 设备在接入时或接入后首次上报时提交、之后不可更改；吊销或删除设备即移出清单，各节点随即拒绝其会话。清单外的对端握手被拒，节点状态显示「拒绝未准入节点」（`peer_not_native`）。细则见 [agent-contract.md](agent-contract.md) 第 2 至 4 节。
- 面板新增接收无 Agent 节点只读上报（在线状态与延迟）的接口；上报只回状态码，不下发指令。
- 凭据撤销后拒绝上报。

## 无 Agent 完整节点（R32，迁移 0048）

| 项 | 规则 |
| --- | --- |
| 角色 | 签发凭证时选择「接入端」（默认，地址取自设备地址池）或「完整节点」（未安装 Agent 的路由器或服务器）。完整节点必须指定地区。重新接入已有设备时沿用其角色与地址，不可更改。 |
| 固定地址 | 完整节点使用该地区服务器段中的固定地址：签发时指定（须为服务器段内的主机地址且未被成员、设备或其他未使用的完整节点凭证占用），或留空，在接入时取最低的可用地址。指定的地址在凭证使用、撤回或过期前保留，Agent 节点入网时也会避开；地区改网段时清空未使用凭证保留的地址（接入时自动分配），删除地区时一并删除其未使用的凭证。在 PostgreSQL 上，节点、完整节点与设备的地址分配都先锁定所在地区，修改或删除地区也先锁定该地区；涉及多个地区的变更（边界节点、迁移地区）按地区编号升序一次锁定全部地区，死锁或序列化失败时整个事务重试，并发分配不会重复。地区网段、宿主组超网、保留段与完整节点子网的变更依次进行，彼此互不重叠。CI 在 PostgreSQL 上并发运行这些变更。固定地址不会因未使用而回收；迁移地区时取目标地区服务器段中的最低可用地址。 |
| 配置 | 完整节点的配置 `role` 为 `full`，监听 TCP 与 UDP 11010，`subnets.advertise` 为管理员确认的网段。 |
| 通告网段 | 管理员在设备列表中为完整节点确认通告的局域网网段（R17）：私有 IPv4 网段，至多 32 个，不得与任一地区网段、宿主组地址范围、保留网段或其他完整节点已确认的网段重叠。未确认的网段不下发。 |
| 记录 | 设备删除后，完整节点凭证仍保留为记录；未使用的凭证撤回时释放其保留地址。 |

接口：`POST /api/v4/kernel/mesh/enrollments` 增加 `role` 与 `address`；`PUT /api/v4/kernel/mesh/devices/{id}/subnets`（`{"subnets":[…]}`，记入操作日志 `mesh_device_subnets`）。

## 界面

- 地区列表、边界节点、地址段与设备池配置。
- 地区变更申请的审批。
- 节点告警：地址冲突、「地址未受管」、控制面失联。面板用地区当前的固定地址和设备分配记录核对运行中的地区网所见的对端地址。近 3 分钟的上报中存在没有分配记录的区内对端地址时，成员或设备行显示「地址未受管」。
- 安全标记：节点列表按该节点最近一次状态中正在运行（`running`）的网络的 Agent 上报字段 `networks[].forward_secrecy` 显示「未启用前向保密」（为 `false` 时；字段缺失或非布尔视为未知，不显示）。迁移进度与旧网络标记待旧网络记录（核心规格 §15.11.3）就绪后再做。

## 第二阶段规则（迁移 0046）

| 项 | 规则 |
| --- | --- |
| 地区网段 | 所有地区的前缀长度一致（规范 §15.7 第 2 条），新建或修改地区时与已有地区比较。地区代码 2–16 个字符，以字母开头、以字母或数字结尾；有成员或设备的地区不可改代码。 |
| 设备地址 | 地区网段上半部分为设备地址池（去掉最后一个可用地址与广播地址）。最后一个可用地址（如 /16 的 `.255.254`）是该地区的固定解析地址（规范 §15.9.2 第 8 条），不分配给任何节点；地区列表以 `resolver_address` 返回，节点与设备配置以 `dns.resolver_address` 下发；该地址仍被设备占用时暂不下发，地区标记 `resolver_address_held`（「解析地址被占用」）。保留之前已持有该地址的设备标记 `reserved_address`（「占用保留的解析地址」），不参与回收，可在设备列表中「分配新地址」换成地址池中的地址。新设备取最小空闲地址；地址池已满时，才回收连续 30 天未使用的地址中最久未用的一个，原设备失去地址并标记「地址已回收」，可在设备列表中「分配新地址」。「最近使用」在创建、迁区时写入，并在任一组网节点的状态上报列出该地址为对端时刷新。并发分配撞上唯一索引时自动重试三次，仍冲突则返回 409。 |
| 宿主组 | 地址段取自宿主组地址范围（默认 10.127.0.0/16，前缀 /24），与所有地区网段及保留网段不重叠；创建后地址段不变。网关与备用网关须为组网节点，备用网关与网关同一归属地区。 |
| 设备命名 | 宿主组主机使用该组地址段内的地址，由组网关发布；局域网设备使用地区网段与宿主组范围之外的私有地址，由指定网关发布。名称为单个 DNS 标签。 |
| 内网域名 | `名称.地区代码.后缀`，地区为节点或网关的归属地区。节点名按规范 §15.9.2 第 5 条规范化，字符数据固定为 Unicode 15.1.0（`internal/meshregion/nametable-unicode-15.1.0.txt`，由 `config/scripts/gen_mesh_name_table.py` 生成，内核应使用同一份表；文件 SHA-256 为 `f1f486fd79d9fd8b15183a5d4d1a6efa801af64c6744973d0c65ba958010cd7c`，面板测试校验该值，内核尚未引入该表与校验（见 TODO），表变更时两边同步更新），顺序为：逐码点取简单小写映射（U+0130 映射为 `i`，Σ 一律映射为 σ）；字母、数字、连字符以外的 ASCII 字符，以及不是字母（类别 L*）或十进制数字（类别 Nd）的非 ASCII 码点（含组合符号与 15.1.0 未分配的码点）替换为 `-`，不做 NFC；去掉首尾 `-`；结果为纯 ASCII 时截到 63 字节并去掉末尾 `-`；否则转为 `xn--` 加 Punycode（RFC 3492，不做 UTS46 映射），超过 63 字节时逐个去掉编码前的最后一个字符、去掉末尾 `-` 后重新编码，变为纯 ASCII 时按 ASCII 规则处理。规范化后为空的节点不生成域名并单独列出。名称列表每项的 `source` 为 `node`（节点）、`device`（设备）、`host_group`（宿主组主机）、`local`（网关所在局域网设备）或 `external`（外部网络设备，见「外部网络桥接」），只用于面板展示，下发内容不区分来源。管理员录入的设备名与命名须本身是有效 DNS 标签。重名条目全部返回并标记 `duplicate`（R28 已定），并以各自的地址全部下发到节点。后缀按规范 §15.9.2 第 1 条（core #370）：去掉末尾一个点、只把 ASCII 字母转小写后比较（不做 Unicode 大小写映射），须位于 `internal` 之下且至少两级（默认 `mesh.internal`），每级 1–63 个小写字母、数字或连字符（面板另要求连字符不在首尾），最长 172 个字符，使全名不超过 253 个字符；根、任何单级后缀（含 `internal`、`local`、`com`）、`arpa` 及其下（含 `home.arpa`）、`local` 及其下和其他后缀一律拒绝。不合规时面板拒绝保存并在界面给出原因；此前已保存的不合规后缀不下发，节点与免 Agent 设备注册应答的 `dns` 节改为 `enabled: false`，不含名称和 `resolver_address`，设置标出 `name_suffix_invalid`，名称列表标出 `suffix_invalid`，设备不显示全名，直到管理员保存合规后缀（内核同样会拒绝不合规后缀的整份配置）。 |
| 地区显示信息 `region_info` | 规范 §15.6 第 8 条（mesh-module.md `region_info`，内核能力 `mesh_region_info`）：`kind = managed` 的网络项带 `{code, directory, border_addresses}`，`directory` 为全部已启用地区的 `{code, subnet}`（按代码字节序，最多 256 项，本地区保留，本地区的 `subnet` 等于本网络网段），`border_addresses` 为本网络的边界节点（取法同 peers：本地区 home 且 boundary 的成员，以及其他地区边界节点在本网络的非 home 成员行）在本网络的虚拟地址（排序、去重、最多 64 个）；旧网络项不带。设备路径门控同 `mesh_resolver_address`：取本次查询参数 `features`，其次最近一次上报，未列出时省略该键，不写 `null`。Agent 节点始终下发：Agent 只在内核列出 `mesh_region_info` 时交给内核，旧版 Agent 按字段白名单拼装网络项，自然丢弃。变化沿用地区变更通知。只用于显示，不改变路由、通告与访问控制。内核目前不声明该能力，线上不会有设备收到这一节。 |
| 地区变更 | 节点经 Agent 上报 `mesh.region_request` 为自己申请（来源 `member`），管理员也可代为申请（来源 `admin`）。每个节点或设备最多一条待处理申请。批准与拒绝只对仍待处理的申请生效，同时到达的第二个决定返回 409。批准时成员迁入目标地区并获得新地址；成员在申请后已被迁移的，须拒绝。管理员直接迁移（节点「迁移地区」或设备「迁移地区」）记为已批准，记录操作者，并结清待处理申请：目标一致则批准，否则拒绝。 |
| 告警 | 已启用且边界节点少于两台的地区，地区列表返回 `warnings: ["few_boundary_nodes"]`（R19）。网段与 100.64.0.0/10 重叠时返回 `shared_address_space`（「位于共享地址段」，规范 §15.4 与其他组网软件共存）：地区列表（地区网段）、设置（宿主组地址范围）、宿主组列表（地址段）、设备列表（完整节点的通告网段）。该范围仍可使用，仅告警；新建地区、修改设置与通告网段的表单在输入此类网段时即提示。宿主组以节点上报的实例 ID 指名网关：同一地区内（按地区成员关系统计，含其他地区在本地区的边界节点）另有节点上报与网关或备用网关相同的实例 ID 时，宿主组列表返回 `gateway_instance_shared` / `standby_instance_shared`，并在 `gateway_shared_with` / `standby_shared_with` 列出这些节点；仅告警，但备用网关与网关实例 ID 相同时不下发 `backup_gateway`。 |
| 约束 | 担任宿主组网关或备用网关、或发布设备命名的节点，须先调整这些配置才能迁移或移出组网。有设备的地区不可改网段或删除；有待处理申请指向的地区不可删除。 |

接口均在 `/api/v4/kernel/mesh/` 下：`summary`、`settings`、`devices`（含 `regions/{id}/devices`、`devices/{id}/move` 与 `devices/{id}/address`）、`host-groups`、`device-names`、`names`、`changes`（含 `approve`、`reject`），写操作记入操作日志（模块 `mesh`）。

## 外部网络桥接（迁移 0051，R36，内核 0.4）

规范 §15.12。一台同时位于外部网络（其他组网软件的网络）与我方地区网络的 Linux 节点，把外部网络中的指定地址单向导入本地区，只允许名单中的来源访问。

| 项 | 规则 |
| --- | --- |
| 桥接节点 | 须为组网节点（安装 Agent），在其归属地区桥接，每个节点至多一个桥接配置。担任桥接的节点须先删除桥接配置才能迁移或移出组网。成员列表标为「外部网络桥接」。无 Agent 的完整节点暂不支持（见 TODO）。 |
| 外部网卡 | 1–15 个字母、数字或 `_` `.` `@` `-`。 |
| 通告地址 | 1–64 项。单个地址（IPv4 /32、IPv6 /128）可以位于 100.64.0.0/10 或 fd7a:115c:a1e0::/48 内；子网须在私有地址白名单内（10/8、172.16/12、192.168/16、100.64/10、fc00::/7），且不与 100.64.0.0/10、fd7a:115c:a1e0::/48 重叠；不得与任一地区网段、宿主组地址范围或完整节点的通告网段重叠，反之亦然。不发 `shared_address_space` 告警。两台桥接节点可以通告相同地址（冗余）。 |
| 来源名单 | 至多 256 项，按成员身份配置：`node:<节点>`（其在该地区的地址）、`device:<设备编号>`（持有地址与静态公钥时的地址；撤销的设备没有静态公钥，不再展开）、`host_group:<宿主组编号>`（网关归属该地区时的地址段）。保存时每项须属于桥接节点的地区；之后离开该地区的项不再展开，桥接列表标记 `allow_outside_region`。下发时展开为 `/32` 与地址段（`external_bridge.allow`，见接口约定第 2 节）。 |
| 内网域名 | 网关为桥接节点、且地址落在其自身通告地址内的局域网设备命名，名称列表标为 `external`（「外部网络设备」，规范 §15.12 第 5 条），与其他名称一样下发到节点。只看发布该名称的网关自己的桥接：地址落在其他桥接节点通告内的局域网命名仍为 `local`，并以 `bridged_by` 列出这些桥接节点（只列与该网关同一地区的桥接节点；「经 … 桥接」），因为流量经这些节点的桥接转发；命名表单提示外部网络设备选择通告其地址的桥接节点作为网关。分类按当前桥接配置实时计算，修改或删除桥接后即恢复为 `local`。设备命名只接受 IPv4，IPv6 外部设备暂不能命名（见 TODO）。 |
| 待桥接确认 | 地址或地址段从某桥接节点的名单中移出（成员移出、删除、撤销、迁移、地址回收，宿主组删除，名单修改，删除桥接）后记为待确认（`v5_mesh_bridge_hold`），不再分配给节点、设备、完整节点或宿主组，直到该节点上报的已生效名单摘要（`mesh.status` 的 `networks[].externalBridge.allowDigest`，算法见接口约定第 3 节）等于面板对当前名单算出的摘要，且生效时间 `appliedAt` 晚于移出时刻。桥接节点离线期间一直保留，桥接列表标记 `bridge_unconfirmed`（「未确认」）并列出这些地址。设备地址池已满且唯一可回收的闲置地址在名单中时，先从原设备收回该地址，本次请求回 `pool_full`，桥接节点确认后才分配；每个地区同时只收回一个。所有组网变更在 PostgreSQL 上先取同一个咨询锁，名单移出与地址分配不会交错。 |

接口：`GET/POST /api/v4/kernel/mesh/bridges`、`PUT/DELETE /api/v4/kernel/mesh/bridges/{id}`（`{"node","interface","routes":[…],"allow":[…]}`，记入操作日志 `mesh_bridge_create`、`mesh_bridge_update`、`mesh_bridge_delete`）。

## 旧网络迁移桥接（迁移 0059、0060、0063，规范 §15.11.3）

面板登记现有网络（旧网络）的名称、密钥与网段，并指定组网节点作为桥接节点：桥接节点同时收到旧网络项（`kind` 为 `legacy`）与所在地区的网络项，两个网络之间的互通网段由面板计算。本阶段只覆盖录入、桥接节点下发与告警；未迁移节点的下发、迁入地区时自动移出、下线提示与进度统计见 TODO。

| 项 | 规则 |
| --- | --- |
| 旧网络 | 表 `v5_mesh_legacy_network`：`code`（规则同地区代码，与所有地区代码、其他旧网络代码互不相同，创建后不可改，用作下发网络项的 `id` 与密钥封存的附加数据）；`name`（现网网络名，原样保存，1–64 字节、不含控制字符，不得为 `mesh-<任一地区代码>`，各旧网络之间唯一）；`secure_mode`（默认关闭）；`cipher`（`aes-gcm`、`aes-256-gcm`、`chacha20`、`none`，`none` 只在未开启安全模式时允许）；`cidr`（私有 IPv4 网段，前缀长度 8–30，与其他旧网络网段不重叠）；`subnets`（业务网段，至多 64 项，私有 IPv4）；`peers`（旧网络中已有节点的 `host:port`，至多 16 项，可为空）；`listen_port`（迁移 0060，必填，1024–65535，旧网络项在桥接节点上的监听端口，不得等于地区网络端口 11010 与探测应答端口，各旧网络之间唯一，从而同一节点桥接多个旧网络时也不冲突；界面默认取 11011 起第一个未用端口）。旧网络代码与地区代码均不得以 `legacy-local` 开头（保留给 Agent 保留的本地旧网络）。 |
| 网络密钥 | 密钥 1–256 字节，用根密钥派生的专用密钥（HKDF-SHA256，标签 `anixops mesh legacy secret v1`）以 XChaCha20-Poly1305 封存，随机 24 字节随机数，附加数据 `v1|<kek_id>|legacy:<code>`（迁移 0062 起，覆盖格式版本与根密钥版本；`legacy:<code>` 是行的数据），保存为 `v1:<kek_id>:<base64(随机数‖密文)>`（`kek_id` 是根密钥另派生一枚标识密钥的前 8 字节十六进制，只用于区分根密钥）。迁移 0059 的无前缀 AES-256-GCM 旧值只有迁移 0061 能读（运行时不再接受），旧附加数据只有迁移 0062 能读；迁移 0061、0062 与 `mesh reseal-secrets` 把它们改封为当前形式。密钥不进 JSON、不进操作日志、不进错误信息与日志。更新时 `secret` 为空表示不变，非空则重新封存。密钥加密密钥（`module_runtime.ca_kek`，服务启动时取根密钥）未配置或无效时拒绝创建（400 `invalid_request`）；已有旧网络的密钥无法解封时，其桥接节点的整份组网配置暂缓下发（规范 §15.11.3），列表带 `secret_unavailable`，桥接节点的成员警告为 `mesh_config_held`。 |
| 地区网络密钥 | 地区网络密钥（`v5_mesh_region.secret_sealed`，迁移 0061）同样封存：标签 `anixops mesh region secret v1`，附加数据 `region:<地区编号>`（编号不变，代码可改），格式同上（附加数据 `v1|<kek_id>|region:<地区编号>`）；旧列 `secret` 永不再写入明文。创建、补齐与轮换（`rotate-secret`）立即封存；无可用根密钥时创建被拒。已启用地区的密钥无法解封时，该地区所有成员节点的整份组网配置暂缓下发（规范 §15.11.3），列表带 `secret_unavailable`（界面「网络密钥不可用，未下发」），成员警告为 `mesh_config_held`（「组网配置暂缓下发：密钥无法解封」）。 |
| 期望配置中的密钥 | 保存的期望配置不含任何网络密钥明文：`mesh.networks[].secret` 存为引用 `sealed:v1:<region\|legacy>:<地区编号或旧网络代码>:<封存值>`，配置哈希覆盖该引用形式。推送时才在内存中把引用解封为明文（`kernelnodeops.DeliveredDocument`），下发给 Agent 的文档与哈希、修订号不变；任一引用无法解封（含引用损坏）时不发送快照，记日志（不含密钥），该文档按未应用处理，不会下发缺少该网络项的部分文档。更换根密钥并执行 `mesh reseal-secrets --old-root-key <旧密钥文件>`（在同一事务内重封两张表与期望配置，服务须先停止）会使引用变化，各节点因此完整重发一次。迁移 0061 对既有期望配置行就地改写（明文改为引用、重算哈希、修订号加一）；迁移 0062 用新的附加数据重新封存地区、旧网与孤儿的全部值，并同一事务内改写期望配置行中的引用（重算哈希、修订号再加一，各节点因此多收到一次相同内容的配置），改封后立即解封比对，不一致即失败回滚。Agent 回报的配置哈希（`v4_kernel_node_config_status.reported_hash`、`applied_hash`）不以原值入库，而存为 `h1:` 加 HMAC-SHA256（密钥为根密钥派生，标签 `anixops config hash mac v1`）的十六进制，比较时对现算的线上哈希取同样的 HMAC；线上哈希按（期望配置行 id、修订号、存储哈希、根密钥版本）在进程内 LRU 缓存，只缓存哈希。这两列不经任何接口返回。无对应地区或旧网络记录的网络不使迁移失败（否则面板无法升级启动），也不丢弃：其密钥以引用种类 `orphan` 封存（标签 `anixops mesh orphan secret v1`，附加数据 `orphan:<节点引用>:<网络标识>`，引用 `sealed:v1:orphan:<ref>:<封存值>`，`<ref>` 为 `节点引用 + \x00 + 网络标识` 的 base64url），库中不留明文，每个孤儿记一条警告（节点与网络标识，不含密钥）。推送路径永不解封孤儿引用，该节点按无法解封处理而暂缓下发。面板启动时不重建期望配置；下一次重建（`RefreshDesiredConfig` 或 `StoreDesiredConfig`）用当前库中状态替换该行并解除暂缓：已连接且协商 config.v1 的 Agent 在 Hello 和之后每分钟触发重建，其余节点由管理员执行「同步节点」（sync node）解除。`mesh reseal-secrets` 同样重封孤儿引用。 |
| 重叠检查 | 旧网络 `cidr` 不得与任一地区网段、宿主组地址范围、完整节点通告网段、外部桥接通告重叠，业务网段同样不得与地区网段、宿主组地址范围、完整节点通告网段、外部桥接通告重叠；旧网络之间 `cidr` 与业务网段两两不得重叠；反向同样：保存地区网段、宿主组地址范围、完整节点网段与外部桥接通告时排除与旧网络 `cidr` 及业务网段的重叠。地区代码不得等于旧网络代码，地区网络名 `mesh-<代码>` 不得等于旧网络的网络名（409）。保留网段不参与。 |
| 桥接节点 | 表 `v5_mesh_legacy_bridge`：`legacy_network_id`、`node_ref`、`address`。须为组网节点（有归属地区），同一节点可桥接多个旧网络，同一旧网络内节点与地址各唯一；`address` 为旧网络 `cidr` 内的主机地址。担任旧网络桥接的节点须先移除桥接才能迁移地区或移出组网（同外部桥接）。桥接节点须为 Linux：指定时先取该节点最近一次 `mesh.status` 顶层 `platform`（Agent #222），没有则取节点加入时记录的系统（`v5_node.server_os`），都没有则平台未知；非 linux 返回 400 `legacy_bridge_linux_only`，未知返回 400 `legacy_bridge_platform_unknown`。已指定的桥接节点之后确认不是 linux 时，该旧网络 `warnings` 带 `legacy_bridge_platform_unsupported`（界面「桥接节点须为 Linux」），平台未知时带 `legacy_bridge_platform_unknown`；已知非 Linux 的节点不下发它没有过的旧网项，已下发的保持原样（详见 [agent-contract.md](agent-contract.md) 第 2 节）。旧网络的网络名录入后不可更改（更新时名称不同返回 400），按字节全局唯一，且不得等于任何地区网络名 `mesh-<代码>`。指定桥接，以及修改有桥接的旧网络的 `listen_port` 时，还与该节点面板已知的监听端口比对（代理节点启用的入站协议端口、转发节点的端口、API 端口与指标端口、已规划的转发跳端口、跳入口端口、转发清单保留端口），冲突返回 400 并指出用途；面板没有记录的端口（主机上的其他服务、原始配置、临时代理）不比对。 |
| 下发 | 桥接节点的归属地区网络之外多一个网络项，字段为 `id`（旧网络代码）、`name`、`kind: "legacy"`、`secret`、`secure_mode`、`cipher`、`address`（带 `cidr` 前缀长度）、`role: "full"`、`listen`（端口为 `listen_port`）、`peers`、`subnets`，不含 `native_keys`、`routing`、`dns`、`host_groups`、`external_bridge`、`region_request`（接口约定第 2 节）。`peers` 为登记的接入地址加同一旧网络的其他桥接节点（主机地址取法同地区 `peers`，端口为该旧网络的 `listen_port`；登记的接入地址端口保持登记值）；`subnets.advertise` 为全部已启用地区的网段与宿主组地址范围。归属地区网络项的 `subnets.advertise` 追加旧网络 `cidr` 与登记的业务网段（去重、按地址排序）。归属地区停用时不下发旧网络项。 |
| 告警 | 列表每个旧网络按地区给出 `bridges_by_region`（`region_id`、`region_code`、`total`、`online`，含全部已启用地区与有桥接节点的地区）。在线：该节点最近一次状态在 3 分钟内收到（与界面 `STATUS_STALE_MS` 相同），上报的 `networks[]` 中有 `id` 等于旧网络代码、`running` 为真的项，其归属地区网络（`id` 为地区代码）同样 `running`，且节点平台已知为 Linux（非 Linux 或平台未知的桥接节点不转发，不计在线，也不向其归属地区网络项的 `subnets.advertise` 追加旧网网段；旧网络项本身照常下发，视图字段 `forwards` 表示是否转发）。`bridge_alerts`（`code`、`region_id`、`region_code`、`online`、`total`）按（旧网络，有指定桥接的地区）给出：在线 0 台为 `legacy_bridge_missing`（严重），在线 1 台为 `legacy_bridge_insufficient`；没有指定桥接的已启用地区不告警；一台桥接都没指定时只有一项不带地区的 `legacy_bridge_missing`。配置照常下发。`warnings` 只放旧网络级项：`secret_unavailable`、`bridge_address_conflict`（见接口约定）。列表对密钥只验证能否解封，解封的明文字节与派生密钥尽力清零（best-effort；Go 字符串与垃圾回收无法保证内存立即清零，下发路径上同样如此，见 TODO）。 |
| 界面 | 组网页「旧网络」分节：代码、网络名、模式（安全模式 / 默认模式（未启用前向保密））、虚拟子网与业务网段、桥接节点与各地区在线数、告警（严重的 `legacy_bridge_missing` 红色，`legacy_bridge_insufficient` 警告，文案带地区代码与「在线 x / 指定 y」）、监听端口；新建/编辑表单的密钥为密码输入框，编辑时留空表示不变；桥接节点的添加（组网节点加旧网络地址）与移除；添加或移除桥接节点后某（旧网络，地区）的指定数少于 2 台时先弹确认（无冗余）；删除旧网络的确认说明从各桥接节点删除该旧网络并撤回网段、删除保存的密钥、不可撤销且重新创建需要重新录入密钥。创建与修改的应答为与列表相同的视图（不含密钥）。 |
| 本地保留的旧网 | Agent 保留本机安装器配置的旧网并以 `legacy-local`（`-2`、`-3`…）上报（[agent-contract.md](agent-contract.md) 第 3 节）。面板不计入地区统计、`bridges_by_region` 与桥接在线数，不报校验错误；节点成员行显示「本地保留的旧网」徽标与说明，引导按网络名录入同名旧网络（只有确定由该节点担任桥接时才加为桥接，否则保持现状）；每项显示 `running` 与「内核拒收，未应用」状态。以成员视图的 `delivered_ids`（停用地区及其桥接的旧网络不算下发）判断是否本地保留项。面板下发的网络项上的 `legacy_network_unmanaged` 只按 `alerts[].reason` 分类，不解析 `detail`：`config_*` 为成员警告 `local_legacy_config_unreadable`，`name_taken`（同名被扣下）为危险警告 `local_legacy_name_taken`，`port_conflict`（与本机保留旧网的监听端口冲突，Agent 暂缓该面板网络，`detail` 为端口号）为危险警告 `local_legacy_port_conflict`（文案带端口，不提示 takeover，应改用过渡端口或修改冲突端口），无 `reason` 或未知 `reason` 为 `local_legacy_unmanaged`（本机旧网络未受管，原因未知）；`detail` 只作悬停提示。不在任何地区的节点上报空 `networks` 时（Agent #223），只保存其 `platform` 与 `features`，不生成成员视图与地区行。面板不下发本方安装器的接管项，Agent 自行检测本方安装器（见接口约定第 2 节 `takeover`）。按地址计入「仍在旧网」的迁移进度见 TODO（后续 PR）。 |

迁移 0060 给已有的旧网络都写了 `listen_port` 11011，迁移 0063 的 Go 步骤据此纠正：按 `id` 升序，第一个端口合规的网络保留它，其余端口重复、越界或为保留端口的网络取从 11011 起下一个未被占用、且不是 11010、过渡端口 11012、应答端口（已保存的设置，缺省 11013）的端口；只改有冲突的行，重跑不变。表单与后端建议端口同样跳过 11010、已保存的过渡端口与应答端口（缺省 11012、11013）与已用端口，后端另跳过桥接节点的其他已知监听端口。

**过渡端口（R3，迁移 0064）。** 设置项 `transition_port`（全局，缺省 11012，1024–65535，不得等于地区网络端口 11010、探测应答端口与任一旧网络 `listen_port`，双向校验：保存旧网络 `listen_port` 或应答端口时同样拒绝等于过渡端口，设置的 PUT 中省略 `transition_port` 或 `responder_port` 保持已保存的值，传 0 为缺省；界面在端口改变时二次确认，改端口期间各节点分别应用新配置，节点之间的连接会短暂不对称）。旧网来自本机的节点（先于首次下发判断：安装器登记，其次上报的 `legacy-local*` 网络项，再次 `legacy_network_unmanaged` 的 `reason` 为 `kept` 或 `name_taken`；已登记但从未收到 `features` 也按来自本机处理）其地区网络项 `listen` 用过渡端口，指向它的其他节点的 `peers` 同样用该端口；上报不再含 `legacy-local*` 且无未匹配登记后改回地区网络端口。仅作连接方的节点本版同样切换（未做特判）。已登记且旧网名称已录入、但尚未上报能力的节点不被暂缓（暂缓只针对未录入的名称），直接收到完整的地区成员并走过渡端口；这是有意的取舍：安装器的旧网在另一个进程里继续运行，两者不冲突，新版 Agent 也会保留本地旧网。暂缓结束、过渡端口状态改变或登记变化时，通知所有成员重建配置（指向该节点的 `peers` 随之更新）。成员行与登记结果在该节点已知的监听端口占用过渡端口时给出 `transition_port_conflict`（只提示，不拒绝登记）。成员视图 `on_transition_port` 标示。节点上的反向代理、临时代理与 L2 备用的端口，以及旧网络监听端口与过渡端口，在分配或校验处互相避开（反向代理监听端口与 HTTP 端口、临时代理端口、L2 备用中继端口；转发清单保留端口）；列表对旧网络的 `listen_port` 与各桥接节点的其他已知监听端口比对，冲突给 `legacy_port_conflict` 警告与 `port_conflicts`。

**本地旧网登记与扣下（迁移 0064）。** 表 `v5_mesh_node_local_legacy`（`node_ref`、`name` 1–64 字节、不含控制字符且原样保存、`created_at`，`(node_ref,name)` 唯一，每节点至多 16 项，只存名称，不存密钥）。接口（仅管理员）：`GET/POST /api/v4/kernel/mesh/nodes/{node_ref}/local-legacy`、`DELETE …/local-legacy/{id}`，操作日志 `mesh_local_legacy_add`、`mesh_local_legacy_remove`。节点被扣下，当且仅当它有登记名称不等于任一已录入旧网络名，且最近一次上报的 `features` 不含 `mesh_legacy_keep`（无上报视为不含）；没有登记的节点不受影响。被扣下的节点其期望配置的 `mesh` 段与已保存的逐字节一致（取已保存的原始 JSON，不重建、不发空 `networks`、不移除成员），其余段照常更新；已保存配置没有 `mesh` 段则同样不加。例外：从未收到该节点 `features` 的已登记节点，在没有已保存 `mesh` 段（或已保存的本身就是等待形态）时只下发「等待分配」成员 `{"networks": [], "region": {…}}`。录入同名旧网络或 Agent 上报 `mesh_legacy_keep` 后按常规重建。成员视图 `held_for_local_legacy` 给出未录入的名称，界面提示「请先在「旧网络」中录入旧网络 {name}，录入前不向该节点下发组网配置」，内核未上报 `mesh_region_probe` 时另提示升级内核或先录入旧网络。

**下发成员与迁出（迁移 0065，规格 §15.11.3 第 1 条）。** 下发集合 = 指定桥接节点 ∪ 表 `v5_mesh_legacy_member` 中 `state = active` 的节点，以及 `state = migrating_out` 且 `phase = replacing` 的节点。表列：`legacy_id`、`node_ref`、`address`（该节点在旧网中的虚拟地址，旧网项必须带地址，所以多于设计稿的列；加入时给出，取代流程中取本机项上报的地址）、`state`（`active`、`migrating_out`、`migrated`）、`phase`（空或 `replacing`）、`added_at`、`migrate_requested_at`、`migrated_at`；`(legacy_id, node_ref)` 唯一；不存密钥。成员收到旧网项：`listen` 与指向同旧网其他下发集合节点（桥接与成员）的 `peers` 用 `listen_port`，`subnets.advertise` 为空，归属地区网络项不追加旧网网段，不计入桥接在线数与 `bridges_by_region`；成员不转发，所以不限平台（界面对已知的非 Linux 提示）。加入条件：节点有归属地区、不是该旧网的桥接、不在另一个旧网的下发集合中（桥接可桥多个旧网，不受此限）、端口规则同桥接（`nodeports`）；成员行从不删除，迁出后可重新加入。接口（仅管理员）：`GET/POST /api/v4/kernel/mesh/legacy-networks/{id}/members`（单台 `{"node_ref","address"}` 或批量 `{"members":[{"node_ref","address"}]}`，要么全成要么全败）、`POST /api/v4/kernel/mesh/legacy-networks/{id}/members/migrate-out`（`node_ref` 或 `node_refs`）；不提供删除成员接口。操作日志 `mesh_legacy_member_add`、`mesh_legacy_member_migrate_out`。迁出：桥接返回 400 `legacy_bridge_cannot_migrate`；节点最近一次上报须在 3 分钟内且地区网络项 `running`，否则 409 `legacy_migrate_region_not_running`；成功后 `state = migrating_out`、记 `migrate_requested_at`，下一次构建起不含旧网项，并刷新全部成员；节点上报不再含该旧网（`id` 等于旧网代码，或 `legacy-local*` 且 `name` 等于旧网名）后自动转 `migrated`。先取代后迁出：上报含同名 `legacy-local*` 时须带 `mesh_legacy_keep`（否则 409 `legacy_migrate_needs_keep`）且旧网名只对应一个旧网（否则 409 `legacy_migrate_name_ambiguous`）；节点不在下发集合时先加入（`migrating_out` + `replacing`），继续下发，待上报不再含该名称的 `legacy-local*` 且旧网项 `running` 时清除 `phase`，之后按普通迁出撤下。已下发的旧网项只经迁出撤下：节点不能在下发集合中被移出地区或组网，有下发成员的旧网络不能删除。由上报触发的全员刷新（保持状态或过渡端口状态翻转）按节点限频：每 30 秒窗口内第一次立即执行，窗口内的后续翻转合并为窗口结束时的一次；管理员操作不限。 限频的收尾刷新只在内存中：面板重启最多丢失每节点一次收尾刷新，下一次翻转上报或管理员变更会重建全部成员，无需处理。

**迁移进度与下线（迁移 0066，规格 §15.11.3 第 4、5 条）。** 新表 `v5_mesh_legacy_seen`（归属记录：`legacy_id`、`address`、`node_ref` 可空、`source` 为 `report` | `bridge_peers` | `local`、`first_seen_at`、`last_seen_at`；`(legacy_id, address)` 唯一；不存密钥）。`RecordStatus` 处理每份上报时写入：上报中 `id` 等于旧网代码且带 `address`（`report`）；本节点是该旧网桥接且该项 `running` 时的 `peers[].address`（`bridge_peers`，地址等于桥接行、成员行或已记录的我方节点地址时填 `node_ref`）；`name` 与旧网名逐字节相同的 `legacy-local*` 项的 `address`（`local`）。只记旧网网段内的 IPv4；已有行距上次写入不足 5 分钟不写（`node_ref` 由空变为已知时补上），`source` 保留首次来源；保留 30 天，读取忽略更早的行，写入后顺带删除。`GET .../legacy-networks/{id}/progress` 返回 `bridges`（单列）、`migrated`（成员状态 `migrated` 且上报不再含该旧网的地址数）、`still`（`online`、`offline`、`items`：最近 30 天见过、未计入已迁移、不是桥接地址的地址，按地址去重；带 `migrating_out`、`local` 标注）、`total`、`local_unlisted`（最新上报含名称为空或不对应唯一旧网的 `legacy-local*` 的节点数，只计 30 天内收到的上报）与 `incomplete`。一台节点只计入它的下发集合所属旧网（当前成员优先，其次最早加入，再次最早见到）。有 node_ref 的地址按该节点最新上报判在线；原版节点的地址按上次见到时间在新鲜窗口加写入间隔（3 + 5 分钟）内判在线。下发集合中尚未见到的成员也计入「仍在旧网」（离线），以免在它拿到旧网项之前就可下线。

旧网表加列：`ready_since`、`ready_checked_at`、`decommission_state`（空 | `withdrawing` | `done`）、`decommission_requested_at`、`secret_deleted_at`，另加 `decommission_nodes`（逗号分隔的节点引用，即确认集合）。就绪条件（桥接≥1台、全部桥接最新上报新鲜、`still` 为 0、`incomplete` 为假）在每份桥接上报后以及 `GET/POST .../decommission` 时求值；成立则记 `ready_since`，不成立清空，距上次求值超过新鲜窗口（3 分钟）视为漏报先清零再判；`ready_since` 满 24 小时即 `ready`。面板只提示，不自动执行。`GET .../decommission` 返回状态、各条件、`ready_since`/`ready_at`/`ready`、最近 30 天见过的成员、下发集合中离线的节点和（撤下中）待确认的节点。`POST .../decommission`（`{"confirm":true}`）：未就绪 409 `legacy_decommission_not_ready`；成功后记确认集合（桥接行 ∪ 当时可下发的成员行，之后下发集合变化不改变它），`decommission_state = withdrawing`，全员刷新。`withdrawing` 与 `done` 的旧网不下发给任何节点（桥接与成员），地区项不通告其网段，也不因密钥解封失败而暂缓；桥接行与成员行保留。确认集合中每台节点都「确认已撤下」后（离线或未上报则一直等待；定义见下文 #692 审计修复），清空 `secret_sealed`、记 `secret_deleted_at`、状态 `done`、成员行转 `migrated`；此前 `POST .../decommission/cancel` 可回退并恢复下发，`done` 后 409 `legacy_decommission_done`。撤下期间拒绝加桥接、加成员、迁出、修改密钥与端口、删除桥接（409 `legacy_decommissioning`）。删除旧网只允许 `done` 或从未下发（无桥接行、无成员行），否则 409 `legacy_delete_not_decommissioned`；删除桥接在其节点已存期望配置含该旧网项时 409 `legacy_bridge_delivered`。操作日志 `mesh_legacy_decommission`、`mesh_legacy_decommission_cancel`，内容不含密钥。

**#692 审计修复（M1、M2、L1）。** M1：删除密钥不可撤销，所以节点只有同时满足以下条件才算确认（`internal/meshregion/legacydecommission.go` 的 `nodeConfirmed`）：(a) 最新上报收到于 `decommission_requested_at` 之后、不含该旧网、且其归属地区网络 `running`（与迁出的前置条件相同，Agent 应用失败或刚重启上报空 `networks` 都不算）；(b) 节点已存的期望配置（`v4_kernel_node_desired_config`）不再含该旧网项，并且 `v4_kernel_node_config_status` 的 `applied_revision` 等于该期望配置的 `revision`、`applied_hash` 与其哈希相符。哈希比较复用 `kernelnodeops.StoredHashMatches`（存储形式为 `h1:` 加 HMAC，常量时间比较）；因为 `kernelnodeops` 引用 `meshregion`，由它在加载时把函数赋给 `meshregion.AppliedHashMatches`，未赋值或应用哈希未知则一律待定。应用状态由 Agent 的配置回报写入、不触发网状态上报，所以收齐证据后由下一份网状态上报（约每分钟）或 `GET .../decommission` 完成结算。删除密钥时由系统写操作日志（`UserID` 为空、`Username` 为 `system`）`mesh_legacy_key_deleted`，内容为 `legacy_id`、`code` 与确认的节点，不含密钥。M2：`POST .../legacy-networks/{id}/decommission/drop-nodes`（`{"node_refs":[...],"confirm":true}`）只在 `withdrawing` 时可用（`done` 409 `legacy_decommission_done`，其他状态 409 `mesh_conflict`，`confirm` 不为 true 或列表为空 400 `invalid_request`）；所列节点必须全部仍在待定中，否则 409 `mesh_conflict` 并指明节点，全部不处理。成功后把它们从 `decommission_nodes` 移除并立即结算：若再无待定节点则删除密钥，之后无法回退。被移出的节点在下次应用配置前可能仍在运行该旧网，面板不再等待它；每台节点写操作日志 `mesh_legacy_decommission_drop_node`。界面在待确认列表上提供单台与多选「移出确认」，对话框说明上述后果。L1：处于取代阶段的成员，`GET .../members` 带出 `unmanaged_reason`（该旧网项上 `legacy_network_unmanaged` 告警的 `reason`，只传面板已知的取值：`name_taken`、`port_conflict`、`kept`、`config_permission`、`config_invalid`、`config_io`），界面据此显示取代为何不结束。

**#691 审计修复（迁移 0066）。** 停用地区时，若其归属节点是未下线旧网的桥接或下发成员，409 `legacy_region_has_legacy_nodes`（先迁出成员或下线旧网；`withdrawing`、`done` 的旧网不阻止）。加入成员与迁出取代时，节点最新上报中同名 `legacy-local*` 项带地址则以该地址为准，请求的地址不同 409 `legacy_member_address_mismatch`，未给地址时取上报地址；地址若出现在任一桥接新鲜上报的 `peers`，或 30 天内的归属记录里 `node_ref` 为空或是别的节点，409 `mesh_conflict`（本节点自己的本机项地址除外）。`(legacy_id, address)` 在 `state <> migrated` 的成员行上唯一。迁出先检查已有成员状态（已在迁出中原样返回，已迁出 409），再检查地区网络运行与上报新鲜度。`POST .../members/cancel-replace`（`node_ref` 或 `node_refs`）把停在取代阶段的 `migrating_out` + `replacing` 成员改回 `active`、清 `migrate_requested_at`，期间旧网项一直下发；操作日志 `mesh_legacy_member_cancel_replace`。

接口：`GET/POST /api/v4/kernel/mesh/legacy-networks`、`PUT/DELETE /api/v4/kernel/mesh/legacy-networks/{id}`（`{"code","name","secret","listen_port","secure_mode","cipher","cidr","subnets":[…],"peers":[…]}`）、`POST /api/v4/kernel/mesh/legacy-networks/{id}/bridges`（`{"node","address"}`）、`DELETE /api/v4/kernel/mesh/legacy-networks/{id}/bridges/{bridge_id}`，记入操作日志 `mesh_legacy_create`、`mesh_legacy_update`、`mesh_legacy_delete`、`mesh_legacy_bridge_add`、`mesh_legacy_bridge_remove`（内容不含密钥）。变更后推送受影响节点（与外部桥接相同）；删除旧网络时一并删除其桥接与封存的密钥。

## 自定义路径（迁移 0054，内核能力 `mesh_paths`）

管理员为地区内的某个成员（起点）指定到另一成员或某个子网（目标）的路径，依次经过 1–6 个途经节点。面板按成员身份保存，下发时再解析为地址，写入起点所在网络的 `routing.paths`（接口约定第 2 节）。

| 项 | 规则 |
| --- | --- |
| 保存 | 表 `v5_mesh_path`：起点 `source_ref`、目标类型 `target_kind`（`peer` 或 `subnet`）、目标 `target`、途经节点 `via`（逗号分隔）。成员写作 `node:<节点>` 或 `device:<设备编号>`，不保存地址；同一起点对同一目标至多一条（唯一索引，重复回 409）。 |
| 起点 | 组网节点（Agent），或角色为完整节点的无 Agent 设备；接入端设备不可作起点。起点的地区即其归属地区，创建后不可更改。 |
| 目标 | 对端：同一地区的任一成员（接入端设备可作目标），不得是起点自身。子网：私有地址范围内的 IPv4 网段，不得与起点地区网段重叠，也不得落在宿主组网段内且前缀更长（宿主组成员跟随网关的路径，只能以整个宿主组网段为目标）。 |
| 途经节点 | 1–6 项，不重复，不得是起点或对端目标；须为同一地区的组网节点或完整节点设备，接入端设备不可作途经节点。 |
| 下发 | 对端 `{"to_peer": "<虚拟地址>", "via": [...]}`，子网 `{"to_subnet": "<CIDR>", "via": [...]}`，按编号顺序。起点、目标或任一途经节点解析不到当前地区内的地址（已离开地区、设备被删除或失去完整节点角色、没有地址）时，该条不下发，列表标记 `path_member_missing`。 |
| 能力 | Agent 节点的路径由 Agent 按内核能力名单处理（不列出 `mesh_paths` 的内核得到空列表）。无 Agent 的完整节点设备只在最近一次上报或读取配置时的能力名单列出 `mesh_paths` 时才下发路径，否则 `paths` 为空，列表标记 `path_unsupported`。 |
| 清理 | 删除设备或节点移出组网时，凡以其为起点、目标或途经节点的路径一并删除（同一身份以后重新加入时不继承旧路径），设备删除与成员移出的审计内容带 `paths_deleted`；节点或设备迁移到其他地区时，以其为起点的路径删除，仅作为目标或途经节点出现的路径保留并标记 `path_member_missing`。 |
| 状态 | 取起点最近一次 `mesh.status` 中该地区网络的 `paths[]`，条目 `id` 为 `peer:<目标地址>` 或 `subnet:<CIDR>`。列表原样给出 `state`、`reason`、`unreachable`，界面将 `active` 显示为「按自定义路径」、`first_hop_only`「仅保证首段」、`fallback`「已回落」、`pending`「检测中」。 |
| 宿主组 | 子网目标不得位于宿主组网段之内且前缀更长（内核会拒绝起点的整份配置）。保存路径与新建宿主组都先取地址规划锁，相互校验：指定网段包含已有路径的子网目标时拒绝新建宿主组（`409`），自动选段时跳过这类网段；此前已存在的冲突在下发时按当前宿主组重新校验，跳过该路径并标记 `path_target_in_host_group`。 |
| 路由前缀上限 | 内核每个网络的路由信息（第 5 字段）至多 256 个前缀，超过则整份网格配置被拒（`networks[i]:` 前缀的 Invalid）。节点在一个网络内的前缀数为 `subnets.advertise` 的条数加上它作为网关或备用网关的宿主组条数，面板保证不超过 256（`maxRoutePrefixes`）。保存时拒绝（`409 mesh_route_prefixes_exceeded`，消息写明节点、网络与条数）：新建或修改宿主组（网关、备用网关）、新增旧网络桥接、修改旧网络的业务网段（其桥接节点的归属地区网络追加旧网络网段与业务网段）、把节点设为边界节点；恰好 256 允许，宿主组只按网关与备用网关计入。无法在保存时逐一校验的来源（新增或启用地区使边界节点多通告一段、节点加入地区、实例 ID 变化使宿主组归属变化）由下发时兜底：超限时不截断、不丢前缀、不下发空网络，整份组网配置暂缓下发（同 `ErrConfigHeld`：不生成新快照、保留已存的行），日志 `slog.Warn` 写明节点、网络与条数，成员警告为 `route_prefixes_exceeded` 加 `mesh_config_held`。无 Agent 完整节点至多通告 32 个网段、无宿主组，不会超限。 |
| 准入 | 途经节点在本地区尚无静态公钥（未进入准入清单 `native_keys`）时标记 `path_waypoint_not_admitted`，路径照常下发，内核在其准入前回落。 |
| 地址族 | 子网目标目前只支持 IPv4。 |

接口：`GET/POST /api/v4/kernel/mesh/paths`、`PUT/DELETE /api/v4/kernel/mesh/paths/{id}`（`{"source","target","via":[…]}`，`target` 为成员或 CIDR，更新时 `source` 不得改变；记入操作日志 `mesh_path_create`、`mesh_path_update`、`mesh_path_delete`）。校验失败回 400，同一起点与目标重复回 409，未知编号回 404。

## 区域目录、自动选区与迁区建议（迁移 0055–0058，内核能力 `mesh_region_probe`、`mesh_region_request_state`）

协议见 networkcore `docs/protocols/intranet-mesh-appendix.md` D 节；接口字段见接口约定第 2、4、5 节。

| 项 | 规则 |
| --- | --- |
| 偏好区域（D.5） | 入网凭据可带 `preferred_region`（地区代码，签发时校验存在；与 `region_id` 或 `device_id` 同时给出回 400）；组网设置 `preferred_region` 为全面板默认。凭据未指定地区时，面板对每个已启用且有时延的地区算 `score = 时延 × 0.8`（偏好区域，凭据的优先于默认）或 `score = 时延`，取最小者，得分相同依次按 `sort`、`id` 升序（`chooseRegion` 显式排序，不依赖列表顺序）；没有任何已启用地区有时延时回 400。地区被删除后其偏好视为没有。表列：`v5_mesh_enrollment.preferred_region_id`、`v5_mesh_settings.preferred_region_id`（可空）。 |
| 探测应答器端口 | 组网设置 `responder_port`，默认 11013（1–65535，不得等于组网端口 11010）；`v5_mesh_settings.responder_port` 可空，空为默认。 |
| 目录（D.2） | `GET /api/v5/mesh/device/directory`；Agent 节点的目录随配置下发。只列已启用地区中、有边界节点（主成员行 `boundary` 为真）且该节点最近一次 `mesh.status` 的 `region_probe.responder.public_key` 合规（44 字符标准 base64，解码 32 字节，非全零）、且有可探测地址的项；一个地区没有这样的边界节点就整个省略。`borders[].probe` 取节点的单播 IP 字面量（依次为 `server_ip`、`last_public_address`、`host`，不解析主机名；内网地址允许）加响应端口，IPv6 加方括号；`name` 为节点名按 §15.9.2 规范化得到的 DNS 标签，为空时 `node-<节点>`，同一地区重名时附 `-<节点>`。至多 64 个地区、每地区 16 个边界节点。 |
| 区域对象（D.9.1） | `current` 为已下发网络的归属地区代码（该地区网络未下发，例如地区停用时为 `null`），`basis` 为 `latency`（按时延选区）、`credential`（凭据指定）、`admin`（管理员指定或移动）、`migration`（节点申请经批准迁入）。保存在 `v5_mesh_member.region_basis`（主成员行）与 `v5_mesh_device.region_basis`，空按 `admin`。Agent 节点另在 `responder` 给出 `{"listen": ["0.0.0.0:<端口>", "[::]:<端口>"]}`，只对边界节点。 |
| 能力门控 | 设备：只有设备的内核能力名单（查询参数 `features`，否则最近一次上报，接入应答用请求体的 `features`）列出 `mesh_region_probe` 时配置才带顶层 `region`，列出 `mesh_region_request_state` 时才带网络内的 `region_request`；设备拒绝未知字段，门控须精确。Agent 节点：面板始终下发（同 `dns`、`external_bridge`），Agent 按内核能力名单省略。 |
| 自动选区的 Agent 节点（D.5 第 2 条） | 管理员 `POST /api/v4/kernel/mesh/auto-members {"node": "proxy-<id>"}` 把未入网的节点加入「待选区」（表 `v5_mesh_auto_node`，节点唯一，已入网或已待选区回 409；`GET` 列出，`DELETE .../auto-members/{id}` 取消）。待选区节点的成员 `mesh` 为 `{"networks": [], "region": {"current": null, "basis": null, "directory": …}}`。节点的 `mesh.status` 带 `region_probe.regions`（`[{region, rtt_ms}]`）且至少一个已启用地区有时延时，面板用同一选区函数（默认偏好区域）选区，在选定地区的锁下按 AddNode 的方式分配服务器段固定地址（基础 `latency`，非边界），删除待选区记录并推送配置。管理员此后直接 `AddMember` 同一节点则取代待选区。 |
| 撤回（D.7 第 2 条） | 设备 `DELETE /api/v5/mesh/device/region-change`、Agent 的 `mesh.region_request` 载荷 `{"withdraw": true}`：只处理节点或设备自己提出的申请（来源 `member`），管理员发起的待执行移动不受影响；待审批的申请记为 `withdrawn`（保留在地区变更历史，列表可按该状态过滤），仍被显示的被拒申请也记为 `withdrawn` 而清除 `region_request`；没有申请时也成功。 |
| `region_request`（D.7 第 3 条） | 每个网络（Agent 节点为主地区网络）带 `null`，或该成员最近一条地区变更为 `pending`、或为 `rejected` 时的 `{id（字符串）, region（目标地区代码）, state, reason, reject_reason（被拒时为管理员备注）}`；之后有更新的变更（批准、撤回、管理员移动）即为 `null`。只反映成员自己提出的申请（来源 `member`），最近一条为管理员发起的变更时为 `null`；目标地区已删除（地区代码缺失或为空）时也为 `null`。节点的申请、驳回、撤回都立即推送该节点配置。 |
| 迁区建议（D.6、D.9.2） | 节点或设备上报的 `region_probe` 随状态原样保存；设备上报校验 `suggestion` 为 `null` 或 `{region, current_median_ms, suggested_median_ms, since}`（地区代码、非负整数毫秒、RFC 3339 时间），不合规回 400，其他顶层字段不拒绝。成员列表与设备列表的 `region_suggestion` 为 `null` 或该对象，仅作提示，面板不据此移动。 |
