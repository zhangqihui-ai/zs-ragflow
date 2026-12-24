import "../dataset-pickers.css";
import { MissingModelLabel } from "@/components/llm-select/llm-label";
import { useModelTree } from "@/components/model-tree-select";
import { ModelTypeProviderMap } from "@/constants/llm";
import { useFetchBuiltinPipelines } from "@/hooks/use-agent-request";
import { useFetchPipelineVersionCatalog } from "@/hooks/use-pipeline-version-request";
import { parseParserOptionValue } from "@/hooks/use-parser-options";
import { buildEmbeddingOptions } from "../datasets-api";
import { EmbeddingPicker } from "../embedding-picker";
import { ParserPicker } from "../parser-picker";

export function ConfigurationEmbedding({
  modelTypes,
  ownerTenantId,
  value,
  onChange,
  disabled,
  testId,
}: {
  modelTypes: string[];
  ownerTenantId?: string;
  value?: string;
  onChange: (id: string) => void;
  disabled?: boolean;
  testId?: string;
}) {
  const { models, isFetched, isError } = useModelTree({
    modelTypes,
    ownerTenantId,
    providers: ModelTypeProviderMap.embedding,
  });
  const options = buildEmbeddingOptions(models);
  const normalized = options.find((item) => item.alias === value)?.id ?? value ?? "";
  return (
    <EmbeddingPicker
      embedded
      options={options}
      value={normalized}
      onChange={onChange}
      disabled={!!disabled}
      testId={testId}
      fallback={
        !isFetched ? (
          "正在加载模型…"
        ) : isError ? (
          "模型加载失败"
        ) : value ? (
          <MissingModelLabel value={value} ownerTenantId={ownerTenantId} />
        ) : undefined
      }
    />
  );
}

export function ConfigurationParser({
  value,
  onChange,
  outdated,
  invalid,
  disabled,
}: {
  value?: string;
  onChange: (kind: string, id: string, version?: string) => void;
  outdated?: boolean;
  invalid?: boolean;
  disabled?: boolean;
}) {
  const builtins = useFetchBuiltinPipelines();
  const pipelines = useFetchPipelineVersionCatalog();
  const catalog = {
    builtins: builtins.data.canvas ?? [],
    pipelines: pipelines.data ?? [],
    unavailable: [],
  };
  function choose(next: string) {
    const parsed = parseParserOptionValue(next);
    if (parsed) onChange(parsed.kind, parsed.rawId, parsed.versionId);
  }
  const loading =
    (builtins.loading || pipelines.loading) &&
    !catalog.builtins.length &&
    !catalog.pipelines.length;
  return (
    <ParserPicker
      embedded
      catalog={loading ? null : catalog}
      value={value ?? ""}
      onChange={choose}
      disabled={!!disabled}
      outdated={outdated}
      invalid={invalid}
    />
  );
}
