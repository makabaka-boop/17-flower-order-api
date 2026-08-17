# 17｜【纯后端API】花店订单履约管理接口

设计一组服务于社区花店的后端 API，承载商品维护、订单受理、制作安排和交付确认等业务，主要供店员、花艺师与内部接单程序使用。业务代码使用 Go 实现，长期数据保存至 PostgreSQL，服务固定监听 8122 端口。建立客户、花品、商品、订单、订单明细、制作任务和状态记录模型，提供创建、详情、更新、软归档及分页列表接口；订单可按编号、客户、交付日期、花艺师、付款和处理状态组合筛选。创建订单时校验客户联系电话、明细不能为空、数量为正、商品处于可售状态，交付时间不得早于当前时间；价格以最小货币单位保存，订单编号由服务端生成并保持唯一。确认订单后锁定明细价格并生成制作任务，任务可分派给启用的花艺师，状态只能按待制作、制作中、待交付、已完成顺序变化。取消已确认订单需填写原因，已完成订单不可修改；登记付款时累计金额不得超过应收。确认、取消、付款和状态变化均在事务内写入操作记录。提供今日待制作、即将交付、未结清金额和热销商品排行接口。历史订单与状态记录永久保留，其余资源软删除，更新接口校验版本字段。补充迁移脚本、统一错误响应、健康检查、结构化日志和关键接口测试，总代码量控制在 3000 行以内。提供独立多阶段 Dockerfile，以官方多架构基础镜像构建 linux/arm64 与 linux/amd64 镜像，EXPOSE 8122；数据库参数由环境变量注入，同时交付 benzhi.Dockerfile、构建脚本和含 curl 示例的 README。

## 运行与测试

```bash
export DATABASE_URL='postgres://postgres:postgres@127.0.0.1:5432/flower_shop?sslmode=disable'
go run ./cmd/server
go test ./...
```

主要接口包括 `/api/customers`、`/api/flowers`、`/api/products`、`/api/florists`、`/api/orders`、`/api/tasks`、`/api/status-records` 与 `/api/stats/*`。配送管理（迭代三）新增 `/api/couriers`、`/api/zones`、`/api/deliveries` 等接口，详见下文。

```bash
curl http://localhost:8122/healthz
curl -X POST http://localhost:8122/api/customers -H 'Content-Type: application/json' -d '{"name":"张三","phone":"13800000000"}'
curl 'http://localhost:8122/api/orders?page=1&page_size=20&process_status=pending'
docker buildx build --platform linux/arm64,linux/amd64 -t flower-order-api:latest .
docker run --rm -p 8122:8122 -e DATABASE_URL='postgres://postgres:postgres@db:5432/flower_shop?sslmode=disable' flower-order-api:latest
```

## 配送管理（迭代三）

在订单履约链路末尾引入配送环节。迁移脚本 `migrations/002_delivery.sql` 新增 `delivery_couriers`（配送员）、`delivery_zones`（配送区域）、`courier_zones`（配送员—区域多对多映射）、`delivery_orders`（配送单，永久保留、不软删除）、`delivery_tracks`（配送轨迹，不可变历史）五张表。每张订单同一时刻仅允许一张有效（`assigned`/`departed`）配送单，由 `delivery_orders(order_id) WHERE status IN ('assigned','departed')` 的部分唯一索引保证；派单冲突会被翻译为稳定的 `CONFLICT` 错误码。

### 业务规则

- **配送员维护**：`delivery_couriers` 复用花艺师的 `enabled`/`archived_at`/`version` 模式，支持创建/详情/更新/软归档/分页。
- **配送区域**：`delivery_zones.keywords` 为逗号分隔关键词，区域是否覆盖地址以任一关键词作为地址（大小写不敏感）子串为准。
- **仅待交付订单派送**：仅当订单为 `confirmed` 且其全部制作任务到达 `pending_delivery`（制作完成、待交付）时可派送；否则返回 `FAILED_PRECONDITION`。
- **配送员须启用且区域覆盖订单地址**：派单/改派时校验配送员 `enabled` 且未被归档，且其服务区域覆盖客户地址。
- **同订单仅一张有效配送单**：部分唯一索引在数据库层兜底，并发派单时第二张被拒并返回 `CONFLICT`。
- **预计送达不得早于出发**：派单时以当前时间为出发参照，出发时再次校验 `estimated_at >= now`。
- **送达**：登记 `recipient`（签收人，必填）、`signed_at`（签收时间，缺省为当前时间，不得是未来）、`voucher_url`（外部凭证，必填），并在**同一事务**内将全部 `pending_delivery` 制作任务置为 `completed`、订单由 `confirmed` 推进至 `completed` 并写入状态记录。
- **失败登记**：`reason` 必填，订单与制作任务保持原状以便重发；处于 `assigned` 或 `departed` 状态均可登记失败。
- **改派**：`assigned` 配送单原位更换配送员；`failed` 配送单生成一张全新的 `assigned` 配送单，原失败记录作为永久历史保留。`departed`（在途）须先登记失败方可改派，`delivered` 不可改派。
- **轨迹**：派单/改派/出发/送达/失败均向 `delivery_tracks` 写入一条不可变记录，构成永久配送轨迹。
- **事务化**：派单（建单+首条轨迹）、改派（在位更新+轨迹 / 新建+轨迹）、出发、送达（送达+完成订单及任务+状态记录+轨迹）、失败均在单一事务内完成。

### 统计

- 今日待配送：当日交付、状态为 `assigned`/`departed` 的配送单。
- 超时未送达：状态为 `assigned`/`departed` 且 `estimated_at` 早于当前时间的配送单。
- 配送员完成量：按 `delivered` 总数降序，含今日完成数。

### 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST/GET | `/api/couriers`、`/api/couriers/{id}` | 配送员创建/列表/详情/更新(PUT)/软归档(DELETE) |
| POST/GET | `/api/zones`、`/api/zones/{id}` | 配送区域创建/列表/详情/更新/软归档 |
| PUT | `/api/couriers/{id}/zones` | 设置配送员服务区域，body `{"zone_ids":[1,2]}` |
| GET | `/api/couriers/{id}/zones` | 查询配送员服务区域 |
| POST | `/api/orders/{id}/dispatch` | 派单（仅待交付订单），body `{"courier_id":1,"estimated_at":"...","note":"","operator":""}` |
| POST | `/api/deliveries/{id}/reassign` | 改派，body `{"courier_id":2,"estimated_at":"...","note":"","operator":""}` |
| POST | `/api/deliveries/{id}/depart` | 出发，body `{"operator":""}` |
| POST | `/api/deliveries/{id}/deliver` | 送达，body `{"recipient":"李四","signed_at":"...","voucher_url":"https://...","note":"","operator":""}` |
| POST | `/api/deliveries/{id}/fail` | 失败登记，body `{"reason":"客户不在","note":"","operator":""}` |
| GET | `/api/deliveries/{id}` | 配送单详情（含轨迹） |
| GET | `/api/deliveries` | 分页列表，支持 `order_id`/`courier_id`/`status`/`zone_id`/`today`/`overdue` 筛选 |
| GET | `/api/deliveries/{id}/tracks` | 配送轨迹列表 |
| GET | `/api/orders/{id}/delivery` | 订单最新配送单（含轨迹） |
| GET | `/api/stats/today-deliveries` | 今日待配送 |
| GET | `/api/stats/overdue-deliveries` | 超时未送达 |
| GET | `/api/stats/courier-completions` | 配送员完成量统计 |

### 配送流程示例

```bash
# 1) 建配送区域，关联到配送员
curl -X POST http://localhost:8122/api/zones -H 'Content-Type: application/json' \
  -d '{"name":"东区","keywords":"朝阳区,国贸,朝阳路","description":""}'
curl -X POST http://localhost:8122/api/couriers -H 'Content-Type: application/json' \
  -d '{"name":"王骑手","phone":"13900000000","enabled":true}'
curl -X PUT http://localhost:8122/api/couriers/1/zones -H 'Content-Type: application/json' \
  -d '{"zone_ids":[1]}'

# 2) 订单确认并推进制作任务至 pending_delivery 后派单
curl -X POST http://localhost:8122/api/orders/1/dispatch -H 'Content-Type: application/json' \
  -d '{"courier_id":1,"estimated_at":"2026-08-17T18:00:00Z","operator":"店员"}'

# 3) 出发 -> 送达（同事务完成订单与制作任务）
curl -X POST http://localhost:8122/api/deliveries/1/depart -H 'Content-Type: application/json' \
  -d '{"operator":"王骑手"}'
curl -X POST http://localhost:8122/api/deliveries/1/deliver -H 'Content-Type: application/json' \
  -d '{"recipient":"李四","signed_at":"2026-08-17T17:30:00Z","voucher_url":"https://img.example.com/p.png","operator":"王骑手"}'

# 4) 失败 -> 改派重发
curl -X POST http://localhost:8122/api/deliveries/1/fail -H 'Content-Type: application/json' \
  -d '{"reason":"客户不在","operator":"王骑手"}'
curl -X POST http://localhost:8122/api/deliveries/1/reassign -H 'Content-Type: application/json' \
  -d '{"courier_id":2,"estimated_at":"2026-08-17T19:00:00Z","operator":"店员"}'

# 5) 查看轨迹与统计
curl http://localhost:8122/api/deliveries/2
curl 'http://localhost:8122/api/deliveries?courier_id=1&status=delivered&page=1&page_size=20'
curl http://localhost:8122/api/stats/today-deliveries
curl http://localhost:8122/api/stats/overdue-deliveries
curl http://localhost:8122/api/stats/courier-completions
```
