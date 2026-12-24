import { useEffect, useRef, useState, type FormEvent } from "react";
import {
  createDataset,
  deleteDataset,
  embeddingOptions,
  updateDataset,
  type BuiltinParser,
  type DatasetPermission,
  type DatasetRow,
  type Pipeline,
} from "./datasets-api";
import { DatasetVisibility, visibilityChanges } from "./dataset-visibility";
import { EmbeddingPicker } from "./embedding-picker";
import { ParserPicker } from "./parser-picker";
import { FormDialog } from "./form-dialog";
import { readSession } from "./session";

export type DatasetAction =
  | { kind: "create"; permission?: DatasetPermission }
  | { kind: "edit"; dataset: DatasetRow; canChangePermission: boolean }
  | { kind: "delete"; dataset: DatasetRow };
export type ParserCatalog = {
  builtins: BuiltinParser[];
  pipelines: Pipeline[];
  unavailable: string[];
};

export function DatasetDialog({
  action,
  token,
  catalog,
  close,
  finish,
  onError,
  modelsHref,
}: {
  action: DatasetAction;
  token: string;
  catalog: ParserCatalog | null;
  close: () => void;
  finish: (id?: string) => void;
  onError: (error: unknown) => string;
  modelsHref: string;
}) {
  const pending = useRef(false);
  const [editedIds, setEditedIds] = useState<string[]>();
  const [scope, setScope] = useState(
    action.kind === "create"
      ? (action.permission ?? "me")
      : action.kind === "edit"
        ? action.dataset.permission
        : "me",
  );
  const selectedIds =
    editedIds ?? (action.kind === "edit" ? (action.dataset.department_ids ?? []) : []);
  const departmentIds = scope === "department" ? selectedIds : [];
  function changeScope(value: DatasetPermission) {
    setScope(value);
    setError("");
  }
  function changeDepartments(ids: string[]) {
    setEditedIds(ids);
    setError("");
  }
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [models, setModels] = useState<Awaited<ReturnType<typeof embeddingOptions>> | null>(null);
  const [modelId, setModelId] = useState("");
  const [modelError, setModelError] = useState("");
  const [modelRevision, setModelRevision] = useState(0);
  const [parser, setParser] = useState("builtin:general");

  useEffect(() => {
    if (action.kind !== "create") return;
    const controller = new AbortController();
    embeddingOptions(token, controller.signal)
      .then((options) => {
        if (controller.signal.aborted) return;
        setModels(options);
        setModelId(options.defaultId);
      })
      .catch((reason) => {
        if (!controller.signal.aborted) setModelError(onError(reason));
      });
    return () => controller.abort();
  }, [action.kind, token, modelRevision, onError]);

  function dismiss() {
    if (pending.current) return;
    close();
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending.current) return;
    if (readSession() !== token) {
      window.location.reload();
      return;
    }
    const fields = new FormData(event.currentTarget);
    const name = String(fields.get("name") ?? "").trim();
    if (action.kind !== "delete" && !name) {
      setError("请输入知识库名称。");
      return;
    }

    if (
      action.kind !== "delete" &&
      scope === "department" &&
      (currentPermission !== "department" || editedIds !== undefined) &&
      !departmentIds.length
    ) {
      setError("请至少选择一个共享部门。");
      return;
    }
    pending.current = true;
    setBusy(true);
    setError("");
    try {
      if (action.kind === "create") {
        const embedding_model = String(fields.get("model") ?? "");
        const permission = scope as DatasetPermission;
        const [kind, id, version] = String(fields.get("parser") ?? "").split(":");
        if (!embedding_model || !id || (kind === "pipeline" && !version)) {
          setError("请选择 Embedding 模型和解析方式。");
          return;
        }
        const created = await createDataset(
          kind === "pipeline"
            ? {
                name,
                embedding_model,
                permission,
                department_ids: departmentIds,
                parse_type: 2,
                pipeline_id: id,
                pipeline_version_id: version,
              }
            : {
                name,
                embedding_model,
                permission,
                department_ids: departmentIds,
                parse_type: 1,
                parser_id: id,
              },
          token,
        );
        if (!created?.id) throw new Error("后端未返回知识库 ID，请刷新列表核对创建结果。");
        finish(created.id);
      } else {
        if (action.kind === "edit") {
          const description = String(fields.get("description") ?? "");
          const permission = scope;
          await updateDataset(
            action.dataset.id,
            {
              name,
              description,
              ...(action.canChangePermission
                ? visibilityChanges(action.dataset, permission, departmentIds)
                : {}),
            },
            token,
          );
        } else {
          await deleteDataset(action.dataset.id, token);
        }
        finish();
      }
    } catch (reason) {
      setError(onError(reason));
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  const title = { create: "新建知识库", edit: "修改知识库", delete: "删除知识库" }[action.kind];
  const currentPermission = action.kind === "edit" ? action.dataset.permission : "me";
  const parserOptions = catalog?.builtins ?? [];
  const selectedParser =
    parser === "builtin:general" && !parserOptions.some((option) => option.id === "general")
      ? ""
      : parser;
  const canCreate = Boolean(modelId && selectedParser);
  return (
    <FormDialog
      title={title}
      submitLabel={action.kind === "delete" ? "确认删除" : "保存"}
      busy={busy}
      submitDisabled={action.kind === "create" && !canCreate}
      danger={action.kind === "delete"}
      error={error}
      onSubmit={submit}
      onDismiss={dismiss}
    >
      {action.kind === "delete" ? (
        <p>确认删除「{action.dataset.name}」？该操作无法撤销。</p>
      ) : (
        <label>
          名称
          <input
            name="name"
            required
            autoFocus
            defaultValue={action.kind === "edit" ? action.dataset.name : ""}
          />
        </label>
      )}
      {action.kind === "edit" && (
        <label>
          描述
          <textarea name="description" rows={3} defaultValue={action.dataset.description ?? ""} />
        </label>
      )}
      {action.kind !== "delete" && (
        <DatasetVisibility
          scope={scope}
          onChange={changeScope}
          dataset={action.kind === "edit" ? action.dataset : undefined}
          selected={departmentIds}
          onDepartments={changeDepartments}
          disabled={busy || (action.kind === "edit" && !action.canChangePermission)}
        />
      )}
      {action.kind === "create" && (
        <>
          {models ? (
            <EmbeddingPicker
              options={models.options}
              value={modelId}
              onChange={setModelId}
              disabled={busy}
            />
          ) : (
            <div className="role-field">
              Embedding 模型
              <span className="dataset-hint">{modelError || "正在加载模型…"}</span>
            </div>
          )}
          {modelError && (
            <button
              type="button"
              className="button"
              onClick={() => {
                setModelError("");
                setModelRevision((revision) => revision + 1);
              }}
            >
              重新加载模型
            </button>
          )}
          {models?.options.length === 0 && (
            <p className="dataset-hint">
              当前没有可选的 Embedding 模型，请先在<a href={modelsHref}>模型管理</a>中添加。
            </p>
          )}
          <ParserPicker
            catalog={catalog}
            value={selectedParser}
            onChange={setParser}
            disabled={busy}
          />
          {!!catalog?.unavailable.length && (
            <p className="dataset-hint">
              暂时无法加载{catalog.unavailable.join("、")}。关闭后可刷新列表重试。
            </p>
          )}
        </>
      )}
    </FormDialog>
  );
}
