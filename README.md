# 工业遥测帧协议解析与事件路由服务

面向工厂运维与设备接入工程师的纯 API 后端服务：设备以二进制遥测帧上报，
服务完成帧协议解析、完整性校验、CRC16 校验、设备注册校验，将负载转换为
结构化记录，按设备归属与测点类型路由到下行 topic，并持久化到 PostgreSQL。

## 特性

- 自定义 47 字节二进制帧协议解析（帧头 / 长度 / CRC16-MODBUS / 设备号格式）
- 设备、测点映射、路由配置的增删改查 + 变更历史（同事务提交）
- 基于 `(device_no, frame_seq)` 的幂等去重，重复帧仅累加命中次数
- HTTP 二进制帧上报与 TCP 帧上报（复用同一 ingest 管线）
- 记录查询、丢弃日志、变更历史与健康检查 API
- 阈值告警引擎（超限告警 + 确认/恢复状态机 + 告警 topic 路由）
- 下行 outbox 与后台 worker 投递（重试/确认/过期清理/失败查询）
- 统计聚合（上报量、丢弃率、吞吐、在线状态）与统计 API/页面
- 设备与测点 CSV 批量导入及逐行校验
- WebSocket 实时记录与告警推送（/api/v1/ws）
- 定时任务（丢帧汇总、过期 outbox 清理、在线状态重算）
- 可操作前端页面（仪表盘 / 设备 / 测点 / 路由 / 记录 / 丢弃 / 历史 / 统计 / 告警 / 下行队列 / 导入 / 调试页）
- Dockerfile 多阶段构建，兼容 linux/arm64 与 linux/amd64

## 快速开始

```bash
# 1. 启动 PostgreSQL
docker compose up -d postgres

# 2. 运行服务
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/telemetry?sslmode=disable"
go run ./cmd/server
```

访问 http://localhost:8080 打开前端页面。

## 帧协议

| 字段 | 长度 | 说明 |
|------|------|------|
| 帧头 | 2B | 固定 `0xA55A` |
| 版本 | 1B | |
| 长度 | 2B 大端 | 其后至 CRC 前字节数（40） |
| 设备号 | 12B ASCII | `^DEV[0-9]{8}$` |
| 序列号 | 4B uint32 | |
| 时间戳 | 8B Unix 毫秒 | |
| 测点编码 | 8B ASCII | |
| 测点值 | 8B float64 | |
| CRC16 | 2B | MODBUS，覆盖版本至测点值 |

总长 47 字节。

## API 概览

- `GET /healthz` → `{ status: ok, time }`
- `POST /api/v1/frames`（原始二进制请求体）→ `{ status, dedup, hit_count }`
- `POST/GET/PUT/DELETE /api/v1/devices` 与 `/api/v1/devices/{deviceNo}`
- `POST/GET/PUT/DELETE /api/v1/points` 与 `/api/v1/points/{deviceNo}/{pointCode}`
- `POST/GET/PUT/DELETE /api/v1/routes` 与 `/api/v1/routes/{id}`
- `GET /api/v1/records`、`GET /api/v1/drop-logs`、`GET /api/v1/change-history`
- `GET /api/v1/stats`、`GET /api/v1/stats/devices`
- `GET /api/v1/alerts`、`PATCH /api/v1/alerts/{id}/ack`
- `GET /api/v1/outbox`
- `POST /api/v1/importer/devices`、`POST /api/v1/importer/points`
- `GET /api/v1/ws`（WebSocket 实时推送）

统一错误包：`{ error: { code, message, details } }`。

## 测试与校验

```bash
go test -count=1 ./...
scripts/smoke_test.sh
```

## 环境变量

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `HTTP_ADDR` | `:8080` | HTTP 监听地址 |
| `TCP_ADDR` | `:9000` | TCP 帧监听地址 |
| `DATABASE_URL` | 本地 postgres | PostgreSQL 连接串 |
| `STATIC_DIR` | `web` | 静态前端目录 |
