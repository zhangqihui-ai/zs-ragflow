import { useEffect, useState } from "react";
import { api, ApiError, clearSession, loginUrl, readSession } from "./session";

export type Period = "24h" | "7d" | "30d";

export const periods: { value: Period; label: string }[] = [
  { value: "24h", label: "近 24 小时" },
  { value: "7d", label: "近 7 天" },
  { value: "30d", label: "近 30 天" },
];

export const metrics = { calls: "模型调用", total: "Token 消耗", replies: "对话统计" } as const;
export type Metric = keyof typeof metrics;
export type Bucket = {
  calls: number;
  input: number;
  output: number;
  total: number;
};
export type ModelSeries = {
  kind: "chat" | "embedding";
  estimated: number;
  model: string;
  provider: string;
  daily: Bucket[];
};
export type Dashboard = {
  knowledge_bases: number;
  documents: number;
  chats: number;
  trend: { time: string; llm: number; replies: { web: number; share: number; api: number; mcp: number } }[];
  assistants: { id: string; name: string; count: number }[];
  storage_bytes: number;
  model_usage: ModelSeries[];
  period_missing_usage: number;
  updated_at: string;
};

export type Dataset = {
  id: string;
  name: string;
  description?: string | null;
  document_count: number;
  update_time?: number;
  create_time?: number;
};

type DashboardState =
  | { status: "loading" | "error" | "forbidden" }
  | { status: "demo" | "live"; summary: Dashboard; datasets: Dataset[] | null };

const day = 86_400_000;

function demoData(period: Period): DashboardState {
  const count = { "24h": 24, "7d": 7, "30d": 30 }[period];
  const end = new Date();
  const trend = Array.from({ length: count }, (_, i) => {
    const llm = [46, 72, 58, 95, 70, 114, 89][i % 7];
    return { time: new Date(
      end.getTime() - (count - i - 1) * (period === "24h" ? day / 24 : day),
    ).toISOString(),
    llm, replies: { web: llm - 24, share: 8, api: 12, mcp: 4 },
    };
  });
  return {
    status: "demo",
    summary: {
      knowledge_bases: 12,
      documents: 826,
      chats: 6,
      trend,
      assistants: [{id:"demo",name:"产品助手",count:trend.reduce((n,p) => n + p.llm,0)}],
      storage_bytes: 360000000,
      updated_at: end.toISOString(),
      period_missing_usage: 0,
      model_usage: ["Qwen3", "DeepSeek", "BGE-M3", ""].map((model, j) => ({
        model,
        provider: "",
        kind: j === 2 ? "embedding" : "chat",
        estimated: 0,
        daily: trend.map(({ llm }, i) => {
          const input = llm * (4 - j) * (35 + ((i * (j + 2)) % 31));
          const output = j === 2 ? 0 : llm * (4 - j) * 14;
          const calls = j === 2 ? llm * 2 : j === 3 ? llm % 3 : Math.floor(llm / 3) * (2 - j);
          return {
            calls,
            input,
            output,
            total: input + output,
          };
        }),
      })),
    },
    datasets: [
      {
        id: "product",
        name: "产品文档",
        description: "功能说明、操作指南和版本记录",
        document_count: 186,
        update_time: end.getTime(),
      },
      {
        id: "engineering",
        name: "研发知识库",
        description: "技术规范、架构方案和开发手册",
        document_count: 142,
        update_time: end.getTime() - day,
      },
      {
        id: "support",
        name: "客户支持手册",
        description: "常见问题与标准服务流程",
        document_count: 98,
        update_time: end.getTime() - 2 * day,
      },
    ],
  };
}

export function useDashboard(period: Period, enabled: boolean, workspaceId?: string) {
  const [session, setSession] = useState(readSession);
  const [revision, setRevision] = useState(0);
  const [result, setResult] = useState<{ key: string; session: string; data: DashboardState }>();
  const key = workspaceId + "/" + period + "/" + revision;

  useEffect(() => {
    const syncSession = () => setSession(readSession());
    window.addEventListener("focus", syncSession);
    return () => window.removeEventListener("focus", syncSession);
  }, []);

  useEffect(() => {
    if (!session || !enabled) return;
    const controller = new AbortController();
    const signal = controller.signal;
    Promise.all([
      api<Dashboard>("/api/v1/system/dashboard?period=" + period, { signal }, session),
      api<Dataset[]>(
        "/api/v1/datasets?page=1&page_size=5&sort=update_time:desc",
        { signal },
        session,
      ).catch(() => null),
    ])
      .then(([summary, datasets]) => {
        if (signal.aborted) return;
        setResult({ key, session, data: { status: "live", summary, datasets } });
      })
      .catch((reason) => {
        if (signal.aborted) return;
        const currentSession = readSession();
        if (currentSession !== session) {
          setSession(currentSession);
          return;
        }
        if (reason instanceof ApiError && reason.status === 401) {
          clearSession(session);
          window.location.replace(loginUrl(true));
          return;
        }
        const status = reason instanceof ApiError && reason.status === 403 ? "forbidden" : "error";
        setResult({ key, session, data: { status } });
      });
    return () => controller.abort();
  }, [key, period, session, enabled]);

  const refresh = () => {
    setSession(readSession());
    setRevision((value) => value + 1);
  };
  const data: DashboardState = !session
    ? demoData(period)
    : result?.key === key && result.session === session
      ? result.data
      : { status: "loading" };

  return { data, refresh, hasSession: Boolean(session) };
}
