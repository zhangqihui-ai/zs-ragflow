import { useState, type MouseEvent } from "react";
import { Check, ChevronDown, ChevronRight, Workflow } from "lucide-react";
import { PickerSearch } from "./picker-search";
import type { ParserCatalog } from "./dataset-dialog";
import type { BuiltinParser, Pipeline } from "./datasets-api";
import { useDialogDropdown } from "./settings/use-dialog-dropdown";
import {
  builtinPipelineAppearance,
  compilationAppearance,
  CompilationAvatar,
} from "./settings/compilation-appearance";

const parserLabels: Record<string, string> = {
  general: "通用",
  qa: "问答",
  resume: "简历",
  manual: "手册",
  table: "表格",
  paper: "论文",
  book: "书籍",
  laws: "法规",
  presentation: "演示文稿",
  picture: "图片",
  one: "全文",
  audio: "音频",
  email: "邮件",
  tag: "标签",
};

export function parserLabel(parser: BuiltinParser) {
  return parserLabels[parser.id] ? parser.title + " · " + parserLabels[parser.id] : parser.title;
}

function versionName(version: Pipeline["versions"][number]) {
  return version.alias || version.name || version.id;
}

function ParserIcon({ builtin, pipeline }: { builtin?: string; pipeline?: Pipeline }) {
  const appearance = pipeline
    ? compilationAppearance(pipeline.compilation_kind ?? "")
    : builtinPipelineAppearance(builtin);
  return appearance ? (
    <CompilationAvatar appearance={appearance} />
  ) : (
    <Workflow size={16} aria-hidden="true" />
  );
}

export function ParserPicker({
  catalog,
  value,
  onChange,
  disabled,
  embedded,
  invalid,
  outdated,
}: {
  catalog: ParserCatalog | null;
  value: string;
  onChange: (value: string) => void;
  disabled: boolean;
  embedded?: boolean;
  invalid?: boolean;
  outdated?: boolean;
}) {
  const { id, trigger, panel, close } = useDialogDropdown(320);
  const [kind, selectedId, versionId] = value.split(":");
  const builtins = catalog?.builtins ?? [];
  const pipelines = catalog?.pipelines.filter((item) => item.versions?.length) ?? [];
  const builtin = kind === "builtin" && builtins.find((item) => item.id === selectedId);
  const pipeline =
    kind === "pipeline" ? pipelines.find((item) => item.id === selectedId) : undefined;
  const version = pipeline?.versions.find((item) => item.id === versionId);
  const label = builtin
    ? parserLabel(builtin)
    : pipeline && version
      ? pipeline.name + " · " + versionName(version)
      : catalog
        ? value
          ? "当前解析方式不可用，请重新选择"
          : "请选择解析方式"
        : "正在加载解析选项…";
  const [showPipelines, setShowPipelines] = useState(false);
  const [query, setQuery] = useState("");
  const [activeId, setActiveId] = useState("");
  const search = query.trim().toLowerCase();
  const options = builtins.filter((item) =>
    (parserLabel(item) + " " + item.id).toLowerCase().includes(search),
  );
  const matches = pipelines.filter(
    (item) =>
      item.name.toLowerCase().includes(search) ||
      item.versions.some((v) =>
        [v.name, v.alias].some((text) => text?.toLowerCase().includes(search)),
      ),
  );
  const showVersions = showPipelines && matches.some((item) => item.versions.length > 1);
  const active = matches.find((item) => item.id === activeId);

  function reset() {
    setShowPipelines(!!pipeline || !builtins.length);
    setActiveId(pipeline?.id ?? "");
    setQuery("");
  }
  function switchTab(event: MouseEvent<HTMLButtonElement>) {
    setShowPipelines(event.currentTarget.value === "pipeline");
    setActiveId(pipeline?.id ?? "");
    setQuery("");
  }
  function filter(text: string) {
    setQuery(text);
    setActiveId("");
  }
  function preview(event: MouseEvent<HTMLElement>) {
    setActiveId(event.currentTarget.dataset.pipeline ?? "");
  }
  function choose(event: MouseEvent<HTMLButtonElement>) {
    onChange(event.currentTarget.value);
    close();
  }
  return (
    <div className="role-field parser-picker">
      {!embedded && (
        <>
          <label htmlFor={id}>解析方式</label>
          <input type="hidden" name="parser" value={value} />
        </>
      )}
      <button
        type="button"
        className="form-field"
        ref={trigger}
        id={id}
        aria-label={embedded ? "解析方式" : undefined}
        aria-invalid={invalid}
        title={label}
        onClick={reset}
        disabled={!catalog || disabled}
      >
        {value && <ParserIcon builtin={selectedId} pipeline={pipeline} />}
        <span className="dataset-truncate">{label}</span>
        {outdated && version && <small title="当前绑定的管道已有更新版本">有新版本</small>}
        <ChevronDown size={14} />
      </button>
      <div
        ref={panel}
        className="dataset-picker-options parser-options"
        role="group"
        aria-label="解析方式选择"
      >
        <div className="parser-tabs">
          <button type="button" value="builtin" aria-pressed={!showPipelines} onClick={switchTab}>
            内置解析器
          </button>
          <button type="button" value="pipeline" aria-pressed={showPipelines} onClick={switchTab}>
            数据管道
          </button>
        </div>
        <PickerSearch
          placeholder={showPipelines ? "搜索数据管道" : "搜索解析方式"}
          value={query}
          onChange={filter}
        />
        <div className="department-columns">
          <div key={showPipelines ? "pipeline" : "builtin"}>
            {showPipelines
              ? matches.map((item) => (
                  <div
                    key={item.id}
                    className="parser-row"
                    data-pipeline={item.id}
                    onMouseEnter={preview}
                  >
                    <button
                      type="button"
                      title={item.name}
                      value={"pipeline:" + item.id + ":" + item.versions[0].id}
                      onClick={choose}
                      aria-pressed={pipeline?.id === item.id}
                    >
                      <ParserIcon pipeline={item} />
                      <span className="dataset-truncate">{item.name}</span>
                      {pipeline?.id === item.id && <Check size={14} />}
                    </button>
                    {item.versions.length > 1 && (
                      <button
                        type="button"
                        data-pipeline={item.id}
                        aria-label={"查看版本 · " + item.name}
                        aria-expanded={item.id === activeId}
                        onClick={preview}
                      >
                        <ChevronRight size={14} />
                      </button>
                    )}
                  </div>
                ))
              : options.map((item) => (
                  <button
                    type="button"
                    key={item.id}
                    value={"builtin:" + item.id}
                    aria-pressed={selectedId === item.id && !!builtin}
                    onClick={choose}
                  >
                    <ParserIcon builtin={item.id} />
                    <span className="dataset-truncate" title={parserLabel(item)}>
                      {parserLabel(item)}
                    </span>
                    {builtin && selectedId === item.id && <Check size={14} />}
                  </button>
                ))}
            {!(showPipelines ? matches : options).length && (
              <p>
                {search
                  ? "没有匹配结果"
                  : showPipelines
                    ? "暂无已发布的数据管道"
                    : "暂无内置解析器"}
              </p>
            )}
          </div>
          {showVersions && !active && (
            <div>
              <p>
                点击管道选用最新版
                <br />
                悬停或点击箭头查看版本
              </p>
            </div>
          )}
          {showVersions && active && (
            <div key={"versions:" + active.id}>
              {active.versions.map((item, index) => (
                <button
                  type="button"
                  key={item.id}
                  value={"pipeline:" + active.id + ":" + item.id}
                  aria-pressed={pipeline === active && item.id === versionId}
                  onClick={choose}
                >
                  <span className="dataset-truncate" title={versionName(item)}>
                    {versionName(item)}
                  </span>
                  {index === 0 && <small>最新发布</small>}
                  {pipeline === active && item.id === versionId && <Check size={14} />}
                </button>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
