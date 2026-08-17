# 17｜【纯后端API】花店订单履约管理接口

设计一组服务于社区花店的后端 API，承载商品维护、订单受理、制作安排和交付确认等业务，主要供店员、花艺师与内部接单程序使用。业务代码使用 Go 实现，长期数据保存至 PostgreSQL，服务固定监听 8122 端口。建立客户、花品、商品、订单、订单明细、制作任务和状态记录模型，提供创建、详情、更新、软归档及分页列表接口；订单可按编号、客户、交付日期、花艺师、付款和处理状态组合筛选。创建订单时校验客户联系电话、明细不能为空、数量为正、商品处于可售状态，交付时间不得早于当前时间；价格以最小货币单位保存，订单编号由服务端生成并保持唯一。确认订单后锁定明细价格并生成制作任务，任务可分派给启用的花艺师，状态只能按待制作、制作中、待交付、已完成顺序变化。取消已确认订单需填写原因，已完成订单不可修改；登记付款时累计金额不得超过应收。确认、取消、付款和状态变化均在事务内写入操作记录。提供今日待制作、即将交付、未结清金额和热销商品排行接口。历史订单与状态记录永久保留，其余资源软删除，更新接口校验版本字段。补充迁移脚本、统一错误响应、健康检查、结构化日志和关键接口测试，总代码量控制在 3000 行以内。提供独立多阶段 Dockerfile，以官方多架构基础镜像构建 linux/arm64 与 linux/amd64 镜像，EXPOSE 8122；数据库参数由环境变量注入，同时交付 benzhi.Dockerfile、构建脚本和含 curl 示例的 README。

## 迭代二：售后处理模块

为已确认或已完成的订单新增售后处理能力，包含售后单、售后明细、处理记录与退款记录四张表。售后单只能关联 `confirmed`/`completed` 订单，申请时选择原因（少花 `short`、损坏 `damaged`、延误 `delay`、其他 `other`）并填写说明，可选地关联具体订单明细与问题数量；同一订单在任意时刻只允许存在一张处理中（`pending_review`/`processing`）售后单，由数据库部分唯一索引兜底。处理方案在受理时确定：补制 `remake`、部分退款 `partial_refund`、仅记录 `record_only`。退款累计金额不得超过订单实付金额，补制方案会创建新的制作任务但绝不修改原订单明细。受理、驳回、完成、退款与补制任务创建均在事务内完成并写入处理记录；售后单状态只能按 `pending_review` → `processing` → `completed` 或 `pending_review` → `rejected` 迁移。另提供售后率、退款金额与问题商品排行统计接口。

售后接口（`POST` 创建、`GET` 查询/列表，操作接口均为 `POST`）：

```bash
# 申请售后单（可选关联订单明细与问题数量）
curl -X POST http://localhost:8122/api/aftersales -H 'Content-Type: application/json' -d '{
  "order_id":1,"reason":"short","description":"少花两支","operator":"店员甲",
  "details":[{"order_detail_id":10,"quantity":1}]}'
# 详情 / 分页列表
curl http://localhost:8122/api/aftersales/1
curl 'http://localhost:8122/api/aftersales?page=1&page_size=20&status=processing&reason=short'
# 受理（指定处理方案） / 驳回（需填 reason） / 完成
curl -X POST http://localhost:8122/api/aftersales/1/accept -H 'Content-Type: application/json' -d '{"plan":"partial_refund","operator":"店长"}'
curl -X POST http://localhost:8122/api/aftersales/1/reject -H 'Content-Type: application/json' -d '{"reason":"非质量问题","operator":"店长"}'
curl -X POST http://localhost:8122/api/aftersales/1/complete -H 'Content-Type: application/json' -d '{"operator":"店长"}'
# 退款（plan=partial_refund 时可多次，累计不超过订单实付）/ 补制（plan=remake 时创建新制作任务，不改原明细）
curl -X POST http://localhost:8122/api/aftersales/1/refund -H 'Content-Type: application/json' -d '{"amount":2000,"reason":"部分退款","operator":"财务"}'
curl -X POST http://localhost:8122/api/aftersales/2/remake -H 'Content-Type: application/json' -d '{"operator":"花艺师乙"}'
curl http://localhost:8122/api/aftersales/1/records
# 售后率 / 退款金额 / 问题商品排行
curl http://localhost:8122/api/stats/aftersale-rate
curl http://localhost:8122/api/stats/refund-amount
curl 'http://localhost:8122/api/stats/problem-products?limit=10'
```

## 运行与测试

```bash
export DATABASE_URL='postgres://postgres:postgres@127.0.0.1:5432/flower_shop?sslmode=disable'
go run ./cmd/server
go test ./...
go test -tags=integration ./internal/store/   # 需可连通的 PostgreSQL，验证售后 SQL 链路
```

主要接口包括 `/api/customers`、`/api/flowers`、`/api/products`、`/api/florists`、`/api/orders`、`/api/tasks`、`/api/aftersales`、`/api/status-records` 与 `/api/stats/*`。

```bash
curl http://localhost:8122/healthz
curl -X POST http://localhost:8122/api/customers -H 'Content-Type: application/json' -d '{"name":"张三","phone":"13800000000"}'
curl 'http://localhost:8122/api/orders?page=1&page_size=20&process_status=pending'
docker buildx build --platform linux/arm64,linux/amd64 -t flower-order-api:latest .
docker run --rm -p 8122:8122 -e DATABASE_URL='postgres://postgres:postgres@db:5432/flower_shop?sslmode=disable' flower-order-api:latest
```
