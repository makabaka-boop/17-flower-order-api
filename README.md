# 17｜【纯后端API】花店订单履约管理接口

设计一组服务于社区花店的后端 API，承载商品维护、订单受理、制作安排和交付确认等业务，主要供店员、花艺师与内部接单程序使用。业务代码使用 Go 实现，长期数据保存至 PostgreSQL，服务固定监听 8122 端口。建立客户、花品、商品、订单、订单明细、制作任务和状态记录模型，提供创建、详情、更新、软归档及分页列表接口；订单可按编号、客户、交付日期、花艺师、付款和处理状态组合筛选。创建订单时校验客户联系电话、明细不能为空、数量为正、商品处于可售状态，交付时间不得早于当前时间；价格以最小货币单位保存，订单编号由服务端生成并保持唯一。确认订单后锁定明细价格并生成制作任务，任务可分派给启用的花艺师，状态只能按待制作、制作中、待交付、已完成顺序变化。取消已确认订单需填写原因，已完成订单不可修改；登记付款时累计金额不得超过应收。确认、取消、付款和状态变化均在事务内写入操作记录。提供今日待制作、即将交付、未结清金额和热销商品排行接口。历史订单与状态记录永久保留，其余资源软删除，更新接口校验版本字段。补充迁移脚本、统一错误响应、健康检查、结构化日志和关键接口测试，总代码量控制在 3000 行以内。提供独立多阶段 Dockerfile，以官方多架构基础镜像构建 linux/arm64 与 linux/amd64 镜像，EXPOSE 8122；数据库参数由环境变量注入，同时交付 benzhi.Dockerfile、构建脚本和含 curl 示例的 README。

## 运行与测试

```bash
export DATABASE_URL='postgres://postgres:postgres@127.0.0.1:5432/flower_shop?sslmode=disable'
go run ./cmd/server
go test ./...
```

主要接口包括 `/api/customers`、`/api/flowers`、`/api/products`、`/api/florists`、`/api/orders`、`/api/tasks`、`/api/status-records` 与 `/api/stats/*`。

### 客户评价与问题反馈

已完成订单可提交一份主评价，并对订单中的不同明细分别评分、上传图片和添加问题标签。评价按 `pending`、`approved`、`hidden`、`rejected` 状态流转，只有已通过评价允许商家回复，隐藏评价不参与商品评分统计。

```bash
curl -X POST http://localhost:8122/api/reviews -H 'Content-Type: application/json' -d '{"order_id":1,"overall_score":4,"content":"整体满意","images":["https://example.test/order.jpg"],"details":[{"order_detail_id":1,"score":4,"content":"包装完好","tags":["配送稍慢"]}],"operator":"客户"}'
curl -X POST http://localhost:8122/api/reviews/1/audit -H 'Content-Type: application/json' -d '{"version":1,"status":"approved","operator":"店员"}'
curl -X POST http://localhost:8122/api/reviews/1/reply -H 'Content-Type: application/json' -d '{"content":"感谢反馈","operator":"店长"}'
curl 'http://localhost:8122/api/reviews?status=approved&product_id=1&page=1&page_size=20'
curl 'http://localhost:8122/api/stats/product-ratings?product_id=1'
curl 'http://localhost:8122/api/stats/rating-distribution?product_id=1'
curl http://localhost:8122/api/stats/review-tags
curl http://localhost:8122/api/stats/pending-feedback
```

```bash
curl http://localhost:8122/healthz
curl -X POST http://localhost:8122/api/customers -H 'Content-Type: application/json' -d '{"name":"张三","phone":"13800000000"}'
curl 'http://localhost:8122/api/orders?page=1&page_size=20&process_status=pending'
docker buildx build --platform linux/arm64,linux/amd64 -t flower-order-api:latest .
docker run --rm -p 8122:8122 -e DATABASE_URL='postgres://postgres:postgres@db:5432/flower_shop?sslmode=disable' flower-order-api:latest
```
