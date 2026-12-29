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
