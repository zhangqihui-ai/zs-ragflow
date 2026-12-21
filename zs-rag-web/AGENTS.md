# AGENTS.md (`zs-rag-web/`)

本文件用于指导在 **9223 新版前端工作目录（`zs-rag-web/`）** 下的所有前端开发。动手前请先阅读仓库根目录的 `AGENTS.md` 与 `web/AGENTS.md`。

## 最高优先级约束

1. **唯一前端工作目录**：后续所有前端开发、页面改造与验证**全部在 `zs-rag-web/`（端口 9223，Compose 服务名 `frontend-new`）中进行**。**原版 9222（`web/`）不再启动，也不再新增业务页面**；`web/` 仅作已有共享组件的只读复用来源（例如 `web/src/components/create-button.tsx`）。
2. **Docker Compose 开发模式与热加载**：在根目录通过 `docker compose -f docker-compose-dev.yml up --build -d` 启动，保留源码挂载与 Vite HMR；不在宿主机额外执行 `npm run dev`。
3. **Paperclip 视觉风格与主题令牌**：
   - 严格沿用 `zs-rag-web/` 的 Paperclip 风格布局、浅色与深色主题、字体层级、间距与圆角（参考 `zs-rag-web/reference/paperclip/README.md`）。
   - 背景、边框、按钮、菜单和选中态复用共享主题令牌（如 `--surface`、`--border`、`--nav-active-text`、`--creation-primary`），禁止硬编码色值或直接使用 Tailwind 默认色板。
   - 表单控件统一沿用 `zs-rag-web/src/form-controls.css`（带图标搜索框使用 `.form-field` 包裹）。
   - 创建入口优先复用 `web/src/components/create-button.tsx`。

## 常用校验命令（在开发容器内执行）

```bash
docker compose -f docker-compose-dev.yml exec -T frontend-new npm run type-check
docker compose -f docker-compose-dev.yml exec -T frontend-new npm run build
```

## 编码与架构约定

- 仅对接 **Go 后端 API**（`/api/v1/...`），不引入任何 Python/Go 双后端探测或兼容分支。
- 所有用户输入或后端返回的文本必须显式处理溢出（`truncate` / `line-clamp-N` / `break-words` + 父级 `min-w-0`）。
- 遵循 `web/AGENTS.md` 中的通用 React/TypeScript 编码规范（避免 JSX 内联事件处理器、组件与顶层常量使用 `PascalCase`、禁止修改 `web/src/components/ui/` 基础库）。
