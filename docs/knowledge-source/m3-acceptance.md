# 知识源 M3 开发验证

以 docker-compose-dev.yml 的 backend 和 frontend-new 为准，浏览器访问 9223。开发容器自动编译并重启 Go 服务，前端 Vite 热加载生效。

| 编号 | 验证内容与结果 |
| --- | --- |
| D01、D02 | 真实 MySQL 新建、测试连接、手动选择、全选结果、保存、打开数据表和结构、日志、批量启停与编辑配置通过。未关联时立即同步不可用。未覆盖多个库之间滚动恢复 |
| D03 | Go 测试解析实际生成的 Excel，24 行按 10、10、4 拆分，禁用列不输出。仅控制列时阻止隐式输出。未执行真实知识库索引 |
| D04 | 真实 MySQL 测试表保存中文名、隐藏列、脱敏列后预览通过。两种方言的查询构造测试通过。未连接真实 PostgreSQL，未实测跨角色切换 |
| D05 | 临时库新增 city 列，取消后再次检查仍有差异，确认后新字段默认关闭。初始快照检查无差异。移除和改类型使用 Go 测试 |
| R01 | 真实外键读取、新增业务关系和 1366、1024、390 三档 ER 缩放通过，首击 100% 到 125%，SVG 宽度 680 到 850。反向重复由 Go 测试覆盖 |
| S01 | 验证未绑定知识库时禁用运行。未对真实目标执行全量重建、断点续跑或删除 |

## 运行命令

在 Compose 项目执行以下检查。前端构建通过，有大包提示。最后的只读界面与重建入口调整后重新执行了静态检查和类型检查。

```bash
docker compose -f docker-compose-dev.yml exec -T backend bash -lc 'env -u ALLOW_ANY_HOST GOFLAGS=-p=2 bash build.sh --test ./internal/syncer/connector ./internal/service ./internal/dao ./internal/handler ./internal/router -run "Database|Catalog|MySQLConnector|PostgreSQLConnector|Connector|ListLogs|ResumeFailedSync|Rebuild"'
docker compose -f docker-compose-dev.yml exec -T frontend-new sh -c '../web/node_modules/.bin/oxlint src/knowledge-sources src/settings/content.tsx && npm run type-check'
docker compose -f docker-compose-dev.yml exec -T frontend-new npm run build
```

本轮界面截图保留在联调工作区附件中，仓库版仅保留可复现的验证记录。
