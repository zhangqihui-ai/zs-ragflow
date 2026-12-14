import { useState } from "react";
import {
  ArrowRight,
  BookOpen,
  ChevronDown,
  FileText,
  Layers,
  MessageCircle,
  MessagesSquare,
} from "lucide-react";
import {
  metrics,
  periods,
  type Metric,
  type Bucket,
  type Dashboard,
  type Dataset,
  type Period,
} from "./dashboard-data";
import type { Workspace } from "./workspace-api";
import "./dashboard.css";

const number = new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 2 });
const compact = new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 });
const palette = [
  "var(--chart-green)",
  "var(--chart-blue)",
  "var(--chart-violet)",
  "#79b4bc",
  "#c58591",
];
const embeddingColors = ["var(--chart-amber)", "#bf764b", "#e4bc7d"];
const grey = "var(--chart-other)";
const teamPath = "/user-setting/team";
const sum = (values: number[]) => values.reduce((a, b) => a + b, 0);
const combine = (points: Bucket[]) =>
  points.reduce(
    (a, b) => ({
      calls: a.calls + b.calls,
      total: a.total + b.total,
      input: a.input + b.input,
      output: a.output + b.output,
    }),
    { calls: 0, total: 0, input: 0, output: 0 },
  );
const remainder = (p: Bucket) => p.total - p.input - p.output;

type Series = { name: string; color: string; values: number[] };

function UsageChart({
  series,
  trend,
  metric,
}: {
  metric: Metric;
  series: Series[];
  trend: Dashboard["trend"];
}) {
  const [tip, setTip] = useState<{ index: number; left: number; label: string }>();
  function showTip(day: HTMLElement, index: number, label: string) {
    const chart = day.closest(".chart-scroll")!;
    const rect = day.getBoundingClientRect();
    const center = rect.left + rect.width / 2 - chart.getBoundingClientRect().left;
    setTip({ index, left: center, label });
  }
  const totals = trend.map((_, i) => sum(series.map((s) => s.values[i])));
  const peak = Math.max(0, ...series.flatMap((s) => s.values));
  const suffix = metric === "total" ? " Token" : " 次";
  const hourly = trend.length === 24;
  if (!peak) return <div className="token-empty">所选时段暂无{metrics[metric]}记录</div>;
  const unit = 10 ** Math.max(0, Math.floor(Math.log10(peak / 4)));
  const scale = Math.ceil(peak / 4 / unit) * unit * 4;
  return (
    <>
      <div className="usage-legend">
        {series.map((s) => (
          <span key={s.name} title={s.name}>
            <i style={{ background: s.color }} />
            {s.name}
          </span>
        ))}
      </div>
      <div className="chart-area" onPointerLeave={() => setTip(undefined)}>
        <div className="chart-scroll" onScroll={() => setTip(undefined)}>
          <div
            className={trend.length === 7 ? "token-chart week" : "token-chart"}
            style={{ minWidth: trend.length * Math.max(9, series.length * 5 + 5) }}
          >
            {[0, 1, 2, 3, 4].map((i) => (
              <div className="token-grid" key={i} style={{ bottom: i * 25 + "%" }}>
                <span>{compact.format((scale * i) / 4)}</span>
              </div>
            ))}
            {trend.map(({ time }, i) => {
              const day = time.slice(5, 10).replace("-", "/");
              const date = hourly ? time.slice(11, 13) + ":00" : day;
              const label = hourly ? day + " " + date : date;
              return (
                <div
                  key={time}
                  className="token-day"
                  tabIndex={0}
                  onPointerEnter={(e) => showTip(e.currentTarget, i, label)}
                  onFocus={(e) => showTip(e.currentTarget, i, label)}
                  onBlur={() => setTip(undefined)}
                  aria-label={label + "，共 " + totals[i] + suffix}
                >
                  {series.map((s) => (
                    <div
                      key={s.name}
                      style={{
                        height: (100 * s.values[i]) / scale + "%",
                        minHeight: s.values[i] ? 2 : 0,
                        background: s.color,
                      }}
                    />
                  ))}
                  {(trend.length <= 7 || i % (hourly ? 4 : 5) === 0 || i === trend.length - 1) && (
                    <small>{date}</small>
                  )}
                </div>
              );
            })}
          </div>
        </div>
        {tip && (
          <aside
            className="usage-tooltip"
            role="tooltip"
            style={{ "--bar-center": tip.left + "px" } as React.CSSProperties}
          >
            <strong>
              {tip.label} · {number.format(totals[tip.index])}
              {suffix}
            </strong>
            {series
              .filter((s) => s.values[tip.index] > 0)
              .map((s) => (
                <span key={s.name}>
                  <i style={{ background: s.color }} />
                  <em>{s.name}</em>
                  <b>
                    {number.format(s.values[tip.index])}
                    {metric !== "total" && " 次"}
                  </b>
                </span>
              ))}
          </aside>
        )}
      </div>
    </>
  );
}

type MetricControl = { metric: Metric; setMetric: (metric: Metric) => void };

function UsagePanel({
  summary,
  period,
  setPeriod,
  metric,
  setMetric,
}: MetricControl & {
  summary: Dashboard;
  period: Period;
  setPeriod: (value: Period) => void;
}) {
  return (
    <section className="panel token-panel">
      <header>
        <h2>调用统计</h2>
        <div className="segments metric-picker" role="group" aria-label="统计维度">
          {(Object.keys(metrics) as Metric[]).map((key) => (
            <button
              key={key}
              aria-pressed={metric === key}
              onClick={() => setMetric(key)}
            >
              {metrics[key]}
            </button>
          ))}
        </div>
        <div className="segments" role="group" aria-label="统计时段">
          {periods.map((o) => (
            <button
              key={o.value}
              aria-pressed={period === o.value}
              onClick={() => setPeriod(o.value)}
            >
              {o.label}
            </button>
          ))}
        </div>
      </header>
      {metric === "replies" ? (
        <ReplyStats summary={summary} />
      ) : (
        <ModelStats key={metric} summary={summary} metric={metric} />
      )}
    </section>
  );
}

const channels = [
  { key: "web", name: "网页对话", color: "var(--chart-green)" },
  { key: "share", name: "分享对话", color: "var(--chart-amber)" },
  { key: "api", name: "API 对话", color: "var(--chart-blue)" },
  { key: "mcp", name: "MCP 对话", color: "var(--chart-violet)" },
] as const;

function ReplyStats({ summary }: { summary: Dashboard }) {
  const series = channels.map(({ key, name, color }) => ({
    name, color, values: summary.trend.map(point => point.replies[key]),
  }));
  const total = sum(series.map(s => sum(s.values)));
  return (
    <>
      <div className="token-body">
        <div>
          <div className="token-figures reply-figures">
            <span>对话总数<strong>{number.format(total)}</strong></span>
            {series.map(s => <span key={s.name}>{s.name}<strong>{number.format(sum(s.values))}</strong></span>)}
          </div>
          <UsageChart metric="replies" trend={summary.trend} series={series} />
        </div>
        <div className="model-ranking">
          <header><h3>聊天应用调用排行</h3></header>
          {!summary.assistants.length && <p>暂无可见的聊天应用记录</p>}
          {summary.assistants.map((app, index) => (
            <div className="app-rank" key={app.id}>
              <small>{index + 1}</small>
              <span title={app.name}>{app.name}</span>
              <b>{number.format(app.count)} 次</b>
              <small>{number.format(app.count * 100 / total)}%</small>
              <div><div style={{ width: app.count * 100 / total + "%", background: "var(--chart-green)" }} /></div>
            </div>
          ))}
        </div>
      </div>
      <p>每次成功回复计一次，排行仅显示可见的聊天应用。历史普通会话缺少来源标记时计入网页对话，未保存的 API 对话从上线后开始统计。</p>
    </>
  );
}

function ModelStats({ summary, metric }: { summary: Dashboard; metric: Exclude<Metric, "replies"> }) {
  const [selection, select] = useState("");
  const models = summary.model_usage
    .map((m) => {
      const embedding = m.kind === "embedding";
      const name = [m.model || "未归属", m.provider].filter(Boolean).join(" · ");
      return {
        shortName: m.model || "未归属",
        name: embedding ? "向量 · " + name : name,
        embedding,
        estimated: m.estimated,
        id: JSON.stringify([m.kind, m.model, m.provider]),
        daily: m.daily,
        known: Boolean(m.model),
        count: combine(m.daily)[metric],
      };
    })
    .filter((m) => m.count)
    .sort((a, b) => b.count - a.count);
  const chats = models.filter((m) => !m.embedding && m.known);
  const embeddings = models.filter((m) => m.embedding);
  const unknown = models.find((m) => !m.embedding && !m.known);
  function rank(group: typeof models, limit: number, colors: string[], label: string) {
    const rows = group.slice(0, limit).map((m, i) => ({ ...m, color: colors[i] }));
    const rest = group.slice(limit);
    if (rest.length)
      rows.push({
        ...rest[0],
        id: label,
        name: label,
        shortName: label,
        color: colors[limit],
        estimated: sum(rest.map((m) => m.estimated)),
        count: sum(rest.map((m) => m.count)),
        daily: summary.trend.map((_, i) => combine(rest.map((m) => m.daily[i]))),
      });
    return rows;
  }
  const ranked = [
    ...rank(chats, embeddings.length ? 3 : 5, [...palette, "#8e98a4"], "其他问答模型"),
    ...rank(embeddings, 2, embeddingColors, "其他向量模型"),
    ...(unknown ? [{ ...unknown, color: grey }] : []),
  ].sort((a, b) => b.count - a.count);
  const options = [...ranked, ...models.filter((m) => !ranked.some((row) => row.id === m.id))];
  const selected = options.find((m) => m.id === selection);
  const all = combine(models.flatMap((m) => m.daily));
  const stats = selected ? combine(selected.daily) : all;
  const inputColor = selected?.embedding ? embeddingColors[0] : palette[0];
  const total = all[metric];
  const callTotal = selected ? selected.count : total;
  const vectorCalls = sum(embeddings.map((m) => m.count));
  const estimated = selected ? selected.estimated : sum(embeddings.map((m) => m.estimated));
  const visible = selected
    ? [{ ...selected, color: ranked.find((m) => m.id === selected.id)?.color ?? inputColor }]
    : ranked;
  const series =
    selected && metric === "total"
      ? [
          { name: "输入", color: inputColor, values: selected.daily.map((d) => d.input) },
          { name: "输出", color: palette[2], values: selected.daily.map((d) => d.output) },
          { name: "未分类", color: grey, values: selected.daily.map(remainder) },
        ].filter((s) => sum(s.values))
      : visible.map((m) => ({ ...m, values: m.daily.map((d) => d[metric]) }));
  return (
    <>
      <div className="token-body">
        <div>
          <div className="chart-heading">
            <div className="token-figures">
              {metric !== "total" ? (
                <>
                  <span>
                    调用次数
                    <strong>{number.format(callTotal)}</strong>
                  </span>
                  {metric === "calls" && !selected && (
                    <>
                      <span>
                        LLM<strong>{number.format(total - vectorCalls)}</strong>
                      </span>
                      <span>
                        Embedding<strong>{number.format(vectorCalls)}</strong>
                      </span>
                    </>
                  )}
                </>
              ) : (
                <>
                  <span>
                    总用量<strong>{number.format(stats.total)}</strong>
                  </span>
                  <span>
                    <i style={{ background: selected ? inputColor : undefined }} />
                    输入<strong>{number.format(stats.input)}</strong>
                  </span>
                  {!selected?.embedding && (
                    <span>
                      <i style={{ background: selected ? palette[2] : undefined }} />
                      输出<strong>{number.format(stats.output)}</strong>
                    </span>
                  )}
                  {!selected && (
                    <span>
                      <i style={{ background: embeddingColors[0] }} />
                      其中向量输入
                      <strong>{number.format(sum(embeddings.map((m) => m.count)))}</strong>
                    </span>
                  )}
                  {remainder(stats) > 0 && (
                    <span>
                      未分类<strong>{number.format(remainder(stats))}</strong>
                    </span>
                  )}
                </>
              )}
            </div>
            <div className="model-filter">
              {selected ? (
                <i aria-hidden="true" style={{ background: visible[0].color }} />
              ) : (
                <Layers size={14} aria-hidden="true" />
              )}
              <select
                aria-label="选择模型"
                title={selected?.name ?? "全部模型"}
                value={selected?.id ?? ""}
                onChange={(e) => select(e.target.value)}
              >
                <option value="">全部模型</option>
                {options.map((m) => (
                  <option
                    key={m.id}
                    value={m.id}
                    title={m.name}
                    style={
                      {
                        "--model-color":
                          ranked.find((row) => row.id === m.id)?.color ??
                          (m.embedding ? embeddingColors[0] : palette[0]),
                      } as React.CSSProperties
                    }
                  >
                    {m.name}
                  </option>
                ))}
              </select>
              <span aria-hidden="true">{selected?.shortName ?? "全部模型"}</span>
              <ChevronDown size={14} aria-hidden="true" />
            </div>
          </div>
          <UsageChart
            key={metric + selection}
            metric={metric}
            trend={summary.trend}
            series={series}
          />
        </div>
        <div className="model-ranking">
          <header>
            <h3>
              {metric === "total" ? "模型用量排行" : "模型调用排行"}
            </h3>
            {selected && <button onClick={() => select("")}>查看全部</button>}
          </header>
          {!ranked.length && <p>暂无模型记录</p>}
          {ranked.map((m) => (
            <button
              key={m.id}
              title={m.name}
              aria-pressed={m.id === selection}
              onClick={() => select(m.id === selection ? "" : m.id)}
            >
              <i style={{ background: m.color }} />
              <span>{m.name}</span>
              <b>{number.format(m.count)}</b>
              <small>{number.format((m.count * 100) / total)}%</small>
              <div>
                <div style={{ width: (m.count * 100) / total + "%", background: m.color }} />
              </div>
            </button>
          ))}
        </div>
      </div>
      <p>
        {metric === "calls" ? (
          "LLM 按已保存的问答记录统计，有多次调用明细时逐次计数。Embedding 按成功的向量请求批次计数。"
        ) : (
          <>
            统计已保存的问答及向量调用，含估算值。橙色表示向量输入，仅统计功能上线后的调用。
            {estimated > 0 && "其中 " + number.format(estimated) + " 个向量 Token 为估算值。"}
            {unknown && "缺少模型信息的用量列为未归属。"}
            {summary.period_missing_usage > 0 &&
              "本期有 " + summary.period_missing_usage + " 条回复缺少用量记录。"}
          </>
        )}
      </p>
    </>
  );
}

function storageSize(bytes: number) {
  const index = Math.max(0, Math.min(3, Math.floor(Math.log10(bytes || 1) / 3)));
  return number.format(bytes / 1000 ** index) + " " + ["B", "KB", "MB", "GB"][index];
}

export function DashboardContent({
  metric,
  setMetric,
  summary,
  datasets,
  period,
  setPeriod,
  datasetHref,
  datasetsHref,
  assistantsHref,
  workspace,
}: MetricControl & {
  summary: Dashboard;
  datasets: Dataset[] | null;
  period: Period;
  setPeriod: (value: Period) => void;
  datasetHref: (id: string) => string;
  datasetsHref: string;
  assistantsHref: string;
  workspace?: Workspace;
}) {
  const used = workspace?.storage_used_bytes ?? summary.storage_bytes;
  const quota = workspace?.storage_quota_bytes ?? 10_000_000_000;
  const percent = (used / quota) * 100;
  const calls = summary.trend.map((p) => p.llm);
  const peak = Math.max(1, ...calls);
  return (
    <>
      <div className="dash-metrics">
        {[
          { label: "知识库", count: summary.knowledge_bases, icon: BookOpen, href: datasetsHref },
          { label: "文档", count: summary.documents, icon: FileText, href: datasetsHref },
          { label: "聊天应用", count: summary.chats, icon: MessagesSquare, href: assistantsHref },
        ].map(({ label, count, icon: Icon, href }) => (
          <a key={label} className="panel" href={href}>
            <Icon size={16} />
            {label}
            <strong>{number.format(count)}</strong>
          </a>
        ))}
        <div className="panel">
          <MessageCircle size={16} />
          {periods.find((p) => p.value === period)?.label}问答
          <strong>{number.format(sum(calls))}</strong>
          <div className="call-spark">
            {calls.map((n, i) => (
              <span
                key={i}
                title={
                  summary.trend[i].time.slice(0, period === "24h" ? 16 : 10).replace("T", " ") +
                  " · " +
                  n +
                  " 次"
                }
                style={{ height: Math.max(4, (n * 100) / peak) + "%" }}
              />
            ))}
          </div>
        </div>
      </div>
      <UsagePanel
        metric={metric}
        setMetric={setMetric}
        summary={summary}
        period={period}
        setPeriod={setPeriod}
      />
      <div className="dash-bottom">
        <section className="panel">
          <header>
            <h2>最近更新的知识库</h2>
            <a href={datasetsHref}>
              全部知识库 <ArrowRight size={13} />
            </a>
          </header>
          {datasets?.length ? (
            datasets.slice(0, 5).map((d) => (
              <a className="recent-kb" key={d.id} href={datasetHref(d.id)}>
                <BookOpen size={15} />
                <strong>{d.name}</strong>
                <span>{d.document_count} 份文档</span>
                <time>
                  {d.update_time ? new Date(d.update_time).toLocaleDateString("zh-CN") : "—"}
                </time>
              </a>
            ))
          ) : (
            <p>{datasets ? "暂无可见知识库" : "知识库加载失败，请刷新重试"}</p>
          )}
        </section>
        <section className="panel">
          <header>
            <h2>知识库存储</h2>
            {(workspace?.role === "owner" || workspace?.role === "admin") && (
              <a href={teamPath + "?tab=teams"}>
                管理存储 <ArrowRight size={13} />
              </a>
            )}
          </header>
          <div className="quota-summary">
            <strong>{storageSize(used)}</strong> / {storageSize(quota)}
            <span>{number.format(percent)}%</span>
          </div>
          <div className="quota-track">
            <div
              style={{
                width: Math.min(percent, 100) + "%",
                background:
                  percent >= 95
                    ? "#cb6969"
                    : percent >= 80
                      ? "var(--chart-amber)"
                      : "var(--chart-green)",
              }}
            />
          </div>
          <p>
            {percent >= 100
              ? "存储已满，请清理文档或联系管理员调整配额。"
              : "剩余 " + storageSize(quota - used)}
          </p>
        </section>
      </div>
    </>
  );
}
