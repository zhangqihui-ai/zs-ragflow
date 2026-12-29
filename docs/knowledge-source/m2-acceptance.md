# 知识源 M2 验收记录

本轮验证连接器管理、目标目录、多知识库关联、同步控制和日志能力。使用 `docker-compose-dev.yml` 的 Go API、syncer、ingestor、MinIO、MySQL 和 9223 前端，连接器界面只展示定版的 5 类 8 种连接器。未发布至生产。

## 验收结果

| 编号 | 验证内容 | 结果与边界 |
| --- | --- | --- |
| E01 | 连接器白名单与专属配置 | 通过。前端只渲染 Wiki、网盘/对象存储、代码库/研发管理、即时通讯/邮箱、CRM/客服/网页与接口 5 类 8 种连接器。配置表单按类型显示专属字段，隐藏的历史类型不占弹窗空间。未使用真实第三方 SaaS 凭据逐个执行同步。 |
| E02 | 测试连接、保存和编辑 | 通过。测试请求复用现有 Go 连接器校验，保存后列表回显连接状态、周期、目标和最近执行信息。编辑未替换的凭据保持不变，地址、范围或凭据变化后可重新测试。 |
| E03 | 目标目录与知识库关联 | 通过。连接器可配置目标目录并关联多个知识库，目录和知识库目标分开保存。未关联知识库时，数据库同步被阻止。目录采集路径与知识库关联查询分离，未因缺少知识库而过滤目录任务。 |
| E04 | 手动同步、停止、恢复和失败重试 | 通过。手动触发返回任务状态，停止后任务不再写入或覆盖停止状态，恢复和失败重试保留原目标和任务上下文。复杂故障网络下的长时间续跑未覆盖。 |
| E05 | 同步日志 | 通过。日志按连接、目标知识库和状态查询，记录任务状态、开始时间、耗时、错误、重试以及新增、更新、跳过、移除和错误数量。单连接多目标可分别追踪。 |
| E06 | 删除保护与清理范围 | 通过。连接器引用的目标目录及祖先目录受到删除保护。删除连接器不删除用户独立上传的文件，清理只处理该连接器拥有的映射。未对生产历史连接执行删除。 |
| U01 | 主题、窄屏和弹窗布局 | 通过。浅色、深色和 390px 窄屏下配置弹窗可滚动，无横向溢出，单选框保持正常尺寸。 |

## 工程验证

在仓库根目录的开发容器中执行：

```bash
docker compose -f docker-compose-dev.yml exec -T backend bash -c 'env -u ALLOW_ANY_HOST GOFLAGS=-p=2 bash build.sh --test ./internal/syncer/connector ./internal/service ./internal/handler ./internal/router -run "Connector|Sync|Log|Folder|Dataset"'
docker compose -f docker-compose-dev.yml exec -T frontend-new sh -c '../web/node_modules/.bin/oxlint src/knowledge-sources src/settings/content.tsx && npm run type-check'
docker compose -f docker-compose-dev.yml exec -T frontend-new npm run build
```

上述服务包、前端类型检查和构建均通过。浏览器验证使用开发工作区和临时测试数据，未读取或分发现有连接凭据。

## 未验证项

- 未使用真实飞书、Confluence、S3、GitHub、GitLab、Outlook、IMAP 或第三方 REST API 凭据做端到端同步。
- 未完成历史非白名单连接的迁移演练，现有连接仍保留原授权详情和管理能力。
- M3/M4 的数据库结构查看、表数据预览和工作簿能力在各自验收文档中记录，本文件不重复判定。
