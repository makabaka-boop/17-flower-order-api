# 17｜【纯后端API】花店订单履约管理接口

设计一组服务于社区花店的后端 API，承载商品维护、订单受理、制作安排和交付确认等业务，主要供店员、花艺师与内部接单程序使用。业务代码使用 Go 实现，长期数据保存至 PostgreSQL，服务固定监听 8122 端口。建立客户、花品、商品、订单、订单明细、制作任务和状态记录模型，提供创建、详情、更新、软归档及分页列表接口；订单可按编号、客户、交付日期、花艺师、付款和处理状态组合筛选。创建订单时校验客户联系电话、明细不能为空、数量为正、商品处于可售状态，交付时间不得早于当前时间；价格以最小货币单位保存，订单编号由服务端生成并保持唯一。确认订单后锁定明细价格并生成制作任务，任务可分派给启用的花艺师，状态只能按待制作、制作中、待交付、已完成顺序变化。取消已确认订单需填写原因，已完成订单不可修改；登记付款时累计金额不得超过应收。确认、取消、付款和状态变化均在事务内写入操作记录。提供今日待制作、即将交付、未结清金额和热销商品排行接口。历史订单与状态记录永久保留，其余资源软删除，更新接口校验版本字段。补充迁移脚本、统一错误响应、健康检查、结构化日志和关键接口测试，总代码量控制在 3000 行以内。提供独立多阶段 Dockerfile，以官方多架构基础镜像构建 linux/arm64 与 linux/amd64 镜像，EXPOSE 8122；数据库参数由环境变量注入，同时交付 benzhi.Dockerfile、构建脚本和含 curl 示例的 README。

## 运行与测试

```bash
export DATABASE_URL='postgres://postgres:postgres@127.0.0.1:5432/flower_shop?sslmode=disable'
go run ./cmd/server
go test ./...
```

主要接口包括 `/api/customers`、`/api/flowers`、`/api/products`、`/api/florists`、`/api/orders`、`/api/tasks`、`/api/status-records` 与 `/api/stats/*`。

### 花材库存模块

在商品与制作任务之外新增花材库存：以现有 `flowers` 作为花材，建立采购批次、商品配方、库存预留、库存流水与报损记录。商品配方记录每件商品所需花材数量；确认订单生成制作任务时按订单明细预留花材（先到期先出 FEFO），任务完成时扣减预留库存，订单取消时释放尚未消耗的预留量；库存不足时不得确认订单。采购批次校验数量、成本和到期日期，过期批次只能报损；预留、消耗、释放与流水均在事务内完成。

```bash
# 花材入库（批次）
curl -X POST http://localhost:8122/api/purchase-batches -H 'Content-Type: application/json' \
  -d '{"flower_id":1,"quantity":100,"unit_cost":200,"expiry_date":"2026-09-01","note":"晨采"}'
curl 'http://localhost:8122/api/purchase-batches?flower_id=1&expired=no'

# 商品配方（每件商品所需花材数量）
curl -X POST http://localhost:8122/api/products/1/recipe -H 'Content-Type: application/json' \
  -d '{"items":[{"flower_id":1,"quantity":2},{"flower_id":2,"quantity":5}]}'
curl http://localhost:8122/api/products/1/recipe

# 库存查询、低库存、临期、商品可制作数量、流水分页
curl http://localhost:8122/api/stock/flowers
curl http://localhost:8122/api/stock/flowers/1
curl 'http://localhost:8122/api/stock/low?threshold=10'
curl 'http://localhost:8122/api/stock/near-expiry?days=3'
curl http://localhost:8122/api/products/1/makable
curl 'http://localhost:8122/api/stock/ledger?flower_id=1&page=1&page_size=20'

# 报损（过期批次只能报损）
curl -X POST http://localhost:8122/api/scraps -H 'Content-Type: application/json' \
  -d '{"batch_id":1,"quantity":5,"reason":"损耗","operator":"店员"}'
curl 'http://localhost:8122/api/scraps?page=1&page_size=20'
```

```bash
curl http://localhost:8122/healthz
curl -X POST http://localhost:8122/api/customers -H 'Content-Type: application/json' -d '{"name":"张三","phone":"13800000000"}'
curl 'http://localhost:8122/api/orders?page=1&page_size=20&process_status=pending'
docker buildx build --platform linux/arm64,linux/amd64 -t flower-order-api:latest .
docker run --rm -p 8122:8122 -e DATABASE_URL='postgres://postgres:postgres@db:5432/flower_shop?sslmode=disable' flower-order-api:latest
```
