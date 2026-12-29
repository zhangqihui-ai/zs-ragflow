# M5 第一轮联调

基线为 feat/knowledge-sources-m4 的 3704ea66e。使用 docker-compose-dev.yml 的 Go API、syncer、ingestor、MinIO、MySQL、Elasticsearch 和 9223 Vite，PostgreSQL 16 为开发网络临时服务。数据来自专用测试工作区和临时样例库。未发布至生产。

| 验收项 | 观察结果 |
| --- | --- |
| D02、D04 | MySQL 测试请求省略 table_scope，非空 tables 识别为 selected。PostgreSQL 读取 public。两库识别主键，隐藏第三列、第二列固定掩码，拒绝过期结构提交和无知识库的调度。 |
| D03 | 24 行订单通过真实 syncer 同步，日志状态为 3，分片记录 10、10、4。下载 3 份 Excel 逐一读取，均只有 id、name 两列，实际行数与日志一致。 |
| T02 | 同一个知识库文档 ID 在换版前、确认换版后、撤回后，下载的 CSV 内容顺序为 first、next、first。各阶段工作簿均保留原关联。 |
| M01、M02 | MySQL、PostgreSQL 各导出双 Sheet 模板。修改 orders 的唯一表备注，未勾选启停导入，得到 1 项更新、0 冲突。确认后重读正确，旧预览不能重放。冲突文件确认被拒绝。 |
| N01、D04 | 服务层使用 SQLite 回归作者降为 Viewer 后的样本、异常示例和两类备注导出保护，以及跨工作区读目录、工作簿保护。未用第二位真实用户验收。 |
| E01、U01 | 浏览器核对 5 类 8 个入口，390 像素深色主题下分别打开各配置框，弹窗横向溢出均为 0。MySQL 手动选表单选框宽 15 像素。 |
| 知识库解析 | 测试工作区可用向量模型数量为 0。解析请求被接收，随后状态 FAILED，分块为 0。ingestor 报 tokenizer: embedding requested but encoder resolution returned nil。尚未完成索引和检索。 |

本轮界面截图保留在联调工作区附件中，仓库版仅保留可复现的验证记录。

## 复核

在项目根目录执行权限和工作簿回归。

```bash
docker compose -f docker-compose-dev.yml exec -T backend bash -c 'env -u ALLOW_ANY_HOST GOFLAGS=-p=2 bash build.sh --test ./internal/service -run "KnowledgeSourceRoleChange|Workbook|Catalog"'
```

服务包通过。浏览器和接口验证通过本机临时 Playwright 脚本执行，使用工作区会话和临时数据库密码，不随报告分发。下一轮需在配置好向量模型的测试空间重跑解析、索引和检索，补测外部服务真实凭据、故障续跑、历史库迁移与回滚。当前结果仅覆盖上表所列场景。

## M5 第二轮真实联调

基线为 `main` 的 `796067066` 加本轮发现并修复的 `workbookBucket` 32 位哈希补丁（[workbook.go](../../internal/service/workbook.go)）。复用开发栈 `docker-compose-dev.yml`（Go API / admin / syncer / ingestor / MySQL 8 / MinIO / Elasticsearch 8）与「zqh企业空间」活跃向量模型 `qwen3-embedding-0.6b-router`（GPUStack），使用临时注册账号（admin / normal / viewer / 跨空间 outsider）与 `m5-r2-*` 资源执行，联调结束后已全部清理（`115mysql` 与既有业务数据未改动）。

### 联调发现并修复的问题

- **工作簿共享桶超过 MySQL `file.parent_id` 长度限制（P0 #2 回归）**：`tenantID + "-books"` 为 38 字符，真实 MySQL `POST /api/v1/workbooks` 报 `Error 1406 (22001): Data too long for column 'parent_id' at row 1`（SQLite 单测不校验 `varchar(32)` 长度）。已改为 `Hash128("books:" + tenantID)`（32 位小写十六进制，兼容 MySQL 与 MinIO 桶命名规范），并更新 [workbook_test.go](../../internal/service/workbook_test.go) 回归通过。

### 验收结果（13/13 通过）

| 验收项 | 观察结果 |
| --- | --- |
| 工作簿共享桶与协作者 RBAC（P0 #2、P0 #3） | 新建工作簿 `file.parent_id` 为 32 位确定性哈希 `7487fc712e271cd1f85e0e65b7fbd998`；同空间 `normal` 成员可修改表头/启停列并关联至 `team` 可见知识库。 |
| 工作簿解析、索引、检索与版本切换（P0 #1、T02） | 启用真实向量模型解析 `table` 知识库文档（2 chunks），检索命中 `SKU-M5R2-ALPHA`，禁用列 `SECRET-MARGIN-999` 未进入预览与检索索引。经官方重解析接口 `POST /api/v1/datasets/:dataset_id/chunks`，同一文档 ID 依次命中 `ALPHA -> BETA -> ALPHA`（V1 → V2 → 撤回）。 |
| 数据库预览防护与翻页上限（P1 #2） | 样本预览隐藏 `secret_token`、`customer_name` 掩码为 `******`，`page=51` 被后端拒绝。 |
| MySQL 分片同步、解析检索（D03） | 24 行 `orders` 按 10/10/4 同步为 3 份 Excel 并自动解析入库，检索命中 `ORD-M5R2-017`，禁用列 `DB-SECRET-TOKEN-017` 未泄露。 |
| MySQL 范围感知取消与新表确认（P1 #1、P0 #4） | 调度态下切换排除表 `audit_log` 字段保持 `status=5`，切换同步表 `orders` 字段触发取消 `status=2`；`scope=all` 在刷新确认前跳过新表 `m5_unconfirmed`（0 篇），刷新保存后同步入库（1 篇）。 |
| 外部文档源同步、解析检索与移出目录保留（P1 #3） | 白名单 `rest_api` 连接器同步 2 篇文档至托管目录并解析检索命中 `EXT-API-M5R2-ALPHA-901`；模拟用户将 `beta-policy` 移出目标目录后再次同步正常完成，移动文件保留且未被覆盖。 |
| 外部文档源故障恢复 | 第 2 页返回 HTTP 404 触发同步失败（`status=4`）；无断点时 `resume-failed-sync` 按预期拒绝（`checkpoint not found`），恢复上游后重新调度同步成功。 |
| 真实多用户 RBAC 与跨空间隔离（N01） | `viewer` 可只读查看目录与工作簿（示例值已剥离），请求样本预览、改结构、改工作簿配置、导出备注、关联知识库均被拒绝；独立企业空间 outsider 访问目录与工作簿均被拒绝。 |

### 待后续确认的边界项

- `connector_targets.go` 托管目录白名单当前包含 `feishu_wiki`、`confluence`、`s3`、`github`、`gitlab`、`outlook`、`imap`、`rest_api`，不包含 `s3_compatible`（本轮因此改用 `rest_api` 验证托管目录全链路；若后续需支持自建 MinIO/OSS 同步托管目录，需将 `s3_compatible` 纳入白名单并补测）。
- 生产发版前仍建议在预发环境演练一次历史库迁移/回滚，并视业务需要用真实第三方 SaaS 凭据（如飞书、GitHub、IMAP）抽检。
