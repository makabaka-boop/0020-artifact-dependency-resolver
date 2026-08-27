这是一个用 Go 实现的构建产物仓库与依赖解析后端服务，面向内部 CI/CD 流水线提供语义化版本、摘要校验、幂等上传、审计留痕与拓扑依赖解析能力。

## 构建

```bash
go build ./...
```

## 运行

```bash
DATABASE_URL='postgres://artifact:artifact@localhost:5432/artifact?sslmode=disable' go run ./cmd/server
```

服务默认监听 8080 端口（可通过 `PORT` 覆盖），需要 PostgreSQL 12+。

## 测试

```bash
go test -count=1 ./...
```

端到端冒烟测试（需要 docker 与 go）：

```bash
scripts/smoke_test.sh
```

## 打包镜像

```bash
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh my-go-task             # 默认 linux/amd64
./build_benzhi_docker.sh my-go-task linux/arm64 # arm64 构建
docker run -it my-go-task:latest
```
