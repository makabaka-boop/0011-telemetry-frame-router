# 工业遥测帧协议解析与事件路由服务

面向工厂运维与设备接入工程师的纯 API 后端服务：设备以二进制遥测帧上报，
服务完成帧协议解析、完整性校验、CRC16 校验、设备注册校验，将负载转换为
结构化记录，按设备归属与测点类型路由到下行 topic，并持久化到 PostgreSQL。
前端为静态 HTML/CSS/JS（由 Go 静态文件服务托管，无 npm 依赖）。

## 标准构建 / 运行 / 测试命令

```bash
go build ./...      # 编译全量代码（含 cmd/server 与所有 internal 包）
go run ./cmd/server # 启动 HTTP(:8080) + TCP(:9000) 服务
go test ./...       # 运行单元与集成测试
```

运行前需准备 PostgreSQL（可用项目自带 docker-compose.yml 启动）：

```bash
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/telemetry?sslmode=disable"
go run ./cmd/server
```

## 环境变量

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `HTTP_ADDR` | `:8080` | HTTP 监听地址 |
| `TCP_ADDR` | `:9000` | TCP 帧监听地址 |
| `DATABASE_URL` | 本地 postgres | PostgreSQL 连接串 |
| `STATIC_DIR` | `web` | 静态前端目录 |

## 镜像构建（评测）

```bash
./build_benzhi_docker.sh my-go-task            # 默认 linux/amd64
./build_benzhi_docker.sh my-go-task linux/arm64 # 指定 arm64
docker run -it my-go-task:latest
```

镜像基于单阶段官方 `golang:1.22`，保留完整 Go 工具链，构建时已执行
`go mod download` 预下载依赖并 `go build ./...` 预编译，容器启动后离线即可编译与测试。
