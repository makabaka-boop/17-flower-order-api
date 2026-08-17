# 评测说明

花店订单履约服务使用 Go 编写，生产数据保存在 PostgreSQL，固定监听 8122 端口。

```bash
go build ./...
go test ./...
go run ./cmd/server
./build_benzhi_docker.sh flower-order-eval linux/arm64
./build_benzhi_docker.sh flower-order-eval linux/amd64
```

`benzhi.Dockerfile` 保留完整 Go 工具链，并在镜像构建阶段执行依赖下载和编译。
