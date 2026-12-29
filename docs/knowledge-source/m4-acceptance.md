# M4 开发验收记录

使用 docker-compose-dev.yml 的 backend 和 frontend-new，在 9223 端口运行浏览器验证。

| 用例 | 本轮结果 |
| --- | --- |
| T01 | XLSX 包含 orders 和空表。点击第 2 行设置表头，名称重复时生成名称_2。CSV 的前导零、引号内逗号及换行保留。qty 设为整数后标记 1 个异常。 |
| T02 | CSV 列调序后，编号别名跟随 code 列。预览、确认 V2、撤回 V1 通过。仅保留上一版。 |
| M01 | 双 Sheet 模板中仅改 orders 表备注，预览 1 项更新，0 项冲突，确认后读回正确。未勾选时字段启用保持不变。 |
| M02 | 同一表两行备注不一致，显示冲突且禁止确认。单独表备注工作表和公式样式的文字由 Go 测试覆盖。 |

本轮界面截图和示例模板保留在联调工作区附件中，仓库版仅保留可复现的验证记录。

工作簿原件保存在对象存储，预览使用上传文件即时计算。确认换版或导入备注时再次提交该文件，服务端核对预览签名和修订号。关联沿用文件 ID，已解析的知识库文档需重新解析。

本轮没有使用真实数据库联调备注回写，没有在不同角色下交叉验收，也没有实际执行关联知识库后的解析和检索。最终定向检查中 document 和 ingestion/component 包未匹配到测试，仅完成编译。

在对应开发容器内执行的命令如下。

```sh
env -u ALLOW_ANY_HOST GOFLAGS=-p=2 bash build.sh --test ./internal/service ./internal/handler ./internal/router -run 'Workbook|Catalog'
env -u ALLOW_ANY_HOST GOFLAGS=-p=2 bash build.sh --test ./internal/service ./internal/service/file ./internal/service/document ./internal/ingestion/component -run 'Workbook|Catalog|LinkToDatasets|DocumentStorage|GetStorageAddress|DeleteFiles'
../web/node_modules/.bin/oxlint src/knowledge-sources
npm run type-check
```
