项目文档：工业遥测帧协议解析与事件路由服务

一、业务目标与真实使用者
本服务面向工厂运维人员、设备接入工程师与系统集成商，提供一套可独立部署的遥测接入后端：设备以二进制帧上报，服务完成帧协议解析、完整性校验、设备合法性校验、结构化记录落库，并按设备归属与测点类型将事件路由到下游 topic；同时提供设备注册、测点映射、路由配置的增删改查与变更历史留存，以及可操作前端页面（前端计入前端配额，不计入 Go 规模）。使用者通过页面完成设备接入配置、查看解析记录、丢弃原因与变更历史，运维人员通过 /healthz 与统计接口判断服务健康度。

二、核心业务闭环
1) 设备或网关通过 TCP/HTTP 上报二进制遥测帧；2) ingest 模块接收原始字节，按自定义帧协议依次校验帧头、长度、CRC16 与设备号格式；3) 任一校验失败则生成 FrameDropLog 记录丢弃原因并返回明确错误，流程终止；4) 校验通过后读取设备号与序列号，检查设备是否已注册且启用，未注册或禁用则丢弃并记录；5) 以 (device_no, frame_seq) 做幂等去重：首次出现解析为 TelemetryRecord，落库并触发路由，重复帧不重复落库，仅对去重键累加 hit_count；6) 路由模块读取设备归属与测点映射得到 point_type，匹配 RouteConfig，将事件持久化到 PostgreSQL 并转发至对应下行 topic；7) 前端与 API 可查询记录、丢弃日志、配置与变更历史。

三、自定义帧协议
字段依次为：帧头 2B 固定 0xA55A；版本 1B；长度 2B 大端，等于其后至 CRC 前的字节数（40）；设备号 12B ASCII，匹配 ^DEV[0-9]{8}$；序列号 4B uint32；时间戳 8B Unix 毫秒；测点编码 8B ASCII；测点值 8B float64；CRC16 2B（MODBUS，多项式 0x8005，初值 0xFFFF，覆盖版本至测点值字段）。总长 47 字节。

四、实体字段与关系
Device：id、device_no(唯一)、name、plant、status(registered/disabled)、created_at、updated_at、version。PointMapping：id、device_no(FK)、point_code、point_type、unit、alarm_high、alarm_low、status(enabled/disabled)、created_at、updated_at，唯一(device_no, point_code)。RouteConfig：id、name、topic、match_type(device/point_type)、match_value、target、status(enabled/disabled)、created_at、updated_at。TelemetryRecord：id、device_no、point_code、point_type、value、unit、frame_seq、source_ts、ingested_at、route_topic，唯一(device_no, frame_seq)。DedupKey：device_no+frame_seq 联合主键、hit_count、first_seen_at、last_seen_at。FrameDropLog：id、device_no(可空)、frame_seq(可空)、reason、raw_hex 摘要、dropped_at。ChangeHistory：id、entity_type(device/point/route)、entity_key、operation(create/update/delete)、before_json、after_json、operator、changed_at。关系：Device 1:N PointMapping；Device 1:N TelemetryRecord；PointMapping N:1 Device；RouteConfig 1:N TelemetryRecord（按设备或测点类型匹配）；ChangeHistory 多态关联配置实体。

五、状态流转与约束
设备状态：unregistered→registered→disabled；禁用或未注册帧按 reason=unregistered_device 或 device_disabled 丢弃。帧处理状态：received→header_check→length_check→crc_check→device_no_check→register_check→idempotency_check→first(parse/route/persist/forward) 或 duplicate(hit_count 自增)。路由与测点状态：enabled/disabled，禁用后不参与匹配。约束：长度字段必须等于实际帧长；CRC16 必须匹配；设备号格式固定；同一 (device_no, frame_seq) 只能产生一条 TelemetryRecord；配置写操作与 ChangeHistory 同事务提交。

六、API 输入输出与错误语义
统一 JSON 错误包：{ error: { code: 机器可读码, message: 人类可读描述, details: 补充信息 } }。GET /healthz → 200 { status: ok, time: ISO8601 }。POST /api/v1/frames（请求体为原始二进制帧）→ 200 { status: stored, dedup: false } 或 { status: duplicate, hit_count: N }；400 INVALID_FRAME（帧头/长度/设备号格式）；422 FRAME_CRC_FAIL；404 DEVICE_NOT_REGISTERED；500 INTERNAL。设备：POST /api/v1/devices(201)、GET /api/v1/devices(200 列表分页)、GET /api/v1/devices/{deviceNo}、PUT /api/v1/devices/{deviceNo}、DELETE /api/v1/devices/{deviceNo}(204)；错误 400 VALIDATION、404 NOT_FOUND、409 CONFLICT。测点：POST/GET/PUT/DELETE /api/v1/points 及 /api/v1/points/{deviceNo}/{pointCode}，语义同上。路由：POST/GET/PUT/DELETE /api/v1/routes 及 /api/v1/routes/{id}，语义同上。记录：GET /api/v1/records?device_no=&point_code=&start=&end=&limit=&offset= → 200 分页列表。丢弃：GET /api/v1/drop-logs?reason=&start=&end=&limit=&offset=。变更历史：GET /api/v1/change-history?entity_type=&entity_key=&limit=&offset=。所有列表接口返回统一分页结构 { items, total, limit, offset }。

七、持久化与变更留存
PostgreSQL 为唯一事实来源；使用 pgx 连接池与启动时迁移（golang-migrate 风格 SQL 文件）。Device/Point/Route 三张配置表均通过 ChangeHistory 留存 create/update/delete 前后 JSON 快照；写操作在单事务内先改配置再写历史。TelemetryRecord 插入与 DedupKey 计数使用 INSERT ... ON CONFLICT 保证幂等。下行转发采用 outbox 表记录待投递事件，由后台 worker 投递并记录确认状态（扩写阶段落地）。

八、模块边界
cmd/server：入口、依赖装配、优雅退出。internal/config：环境变量与配置结构。internal/db：连接池、迁移执行。internal/crc16：CRC16-MODBUS 纯函数实现。internal/frame：帧常量、解析器、校验器（纯逻辑，无 IO）。internal/model：实体结构与 DTO。internal/device、internal/point、internal/route、internal/record、internal/droplog、internal/history、internal/idempotency：各领域 service+repository，单一职责。internal/httpapi：路由注册、handler、中间件（请求日志、恢复、JSON 错误映射）。internal/tcp：TCP 监听与帧读取，复用 ingest。扩写新增 internal/alert、internal/outbox、internal/stats、internal/importer、internal/ws、internal/job。

九、关键测试
1) frame 解析：合法帧逐字段断言，帧头错误、长度不符、设备号非法分别返回对应错误；2) crc16：已知向量断言（含空输入、单字节、多字节）；3) 幂等去重：同一帧两次上报，首次落库、二次 dedup=true 且 hit_count=2，TelemetryRecord 仅一条；4) 事件路由：不同设备与测点类型匹配到正确 topic，禁用路由不匹配；5) 设备注册：创建、重复创建冲突、更新、禁用后帧丢弃；6) 变更历史：配置更新后产生 create+update 两条历史且 before/after 正确；7) HTTP 集成：/healthz 与错误码映射；8) 扩写阶段：告警阈值、outbox 重试、CSV 导入、WebSocket 推送、统计聚合。

十、启动冒烟与验收场景
Dockerfile 使用多阶段构建，目标平台 linux/arm64 与 linux/amd64，EXPOSE 8080；docker-compose.yml 提供 PostgreSQL 服务与环境变量。scripts/smoke_test.sh：启动真实二进制服务、轮询 GET /healthz 至 200、POST 一条合法帧确认 stored、重复 POST 确认 duplicate、对非法帧确认 4xx，最后 trap EXIT 清理进程与临时数据，失败时以非零退出码退出。验收场景：配置设备与测点→通过调试页上报帧→记录查询页看到记录→丢弃日志页看到非法帧原因→变更历史页看到配置变更；重复帧命中计数递增；下游 topic 收到转发事件（用测试订阅者验证）。

十一、前端可操作页面（前端配额，不计入 Go 规模）
静态前端（HTML+CSS+原生 JS，由 Go 静态文件服务托管）：仪表盘（调用 /healthz 与统计接口）、设备管理页、测点映射页、路由配置页、解析记录查询页、丢弃日志页、变更历史页、帧上报调试页（输入十六进制，前端转 Uint8Array 后 POST /api/v1/frames）。页面通过 fetch 真实调用上述 Go API 并展示错误信息；扩写增加告警页、统计页、导入页与实时推送面板。

十二、两阶段实施计划
（一）初始核心版本
目标：约 1900 行非测试有效 Go 代码、22 个生产 .go 文件（处于 1600–2200 行、18–24 文件区间），完整可运行。范围：config/db/crc16/frame/model/device/point/route/record/droplog/history/idempotency/httpapi/tcp 与 cmd/server，覆盖帧解析、CRC16、设备/测点/路由 CRUD+变更历史、HTTP 二进制上报、幂等去重、记录查询、丢弃日志、健康检查、静态前端、Dockerfile、docker-compose.yml、smoke_test.sh 与关键测试。全部代码被 API、服务或启动路径真实调用，无空实现、复制粘贴与死代码。
（二）第一次业务扩写
目标：约 3300 行非测试有效 Go 代码、36 个生产 .go 文件（处于 2600–3800 行、28–40 文件区间），并满足最终验收非测试 Go 源码严格大于 2000 且小于 5000 行、非测试 .go 文件严格大于 20 且小于 50 个。通过新增真实业务能力完成而非凑代码：1) 阈值告警引擎（测点超限生成 Alert 记录并路由告警 topic，含确认与恢复状态机）；2) 下行转发 outbox 与后台 worker 重试、投递确认与失败查询；3) 统计聚合（设备上报量、丢弃率、吞吐、在线状态）与统计 API/页面；4) 设备与测点 CSV 批量导入及导入结果校验；5) WebSocket 实时记录与告警推送；6) 定时任务（丢帧汇总、过期 outbox 清理）。新增模块均被 API、后台任务或启动路径真实调用，无无调用模块与无意义包装。

十三、实现状态
当前完成：初始核心版本 + 第一次业务扩写。生产模块清单：
- internal/alert：阈值告警引擎（超限生成 Alert、恢复状态机、确认、列表），被 ingest 管线调用；
- internal/outbox：下行 outbox 持久化、后台 worker 重试投递确认、失败/过期清理、查询；
- internal/stats：统计聚合（总上报/丢弃率/吞吐/在线状态/设备统计）与 summary/device API；
- internal/importer：设备与测点 CSV 批量导入，逐行校验并落 import_jobs；
- internal/ws：WebSocket Hub，实时推送 record/alert 事件，/api/v1/ws 接入；
- internal/job：定时任务调度器（丢帧汇总、过期 outbox 清理、在线状态重算）；
- 新增 API：GET /api/v1/stats、/stats/devices、/alerts、PATCH /alerts/{id}/ack、/outbox、POST /importer/devices、/importer/points、GET /api/v1/ws。
- 迁移 002_expansion.sql 新增 alerts、outbox_events、device_stats、import_jobs 表。
测试覆盖：frame/crc16 单元测试、ingest 幂等与路由集成测试、alert 阈值状态机与确认、ws 实时投递、importer 纯函数解析。冒烟脚本补充统计、outbox、CSV 导入断言。

代码质量与规模约束：不得用重复代码、死代码、空实现、无调用模块或无意义包装凑行数；每个生产文件、类型和函数都必须服务于文档中的真实业务路径，并由 API、业务服务、后台任务或启动流程实际使用。
