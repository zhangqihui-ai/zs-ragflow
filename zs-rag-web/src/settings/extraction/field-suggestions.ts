import { useCallback, useEffect, useRef, useState } from 'react';
import { getAuthorization, redirectToLogin } from '../authorization';

export type SuggestedField = {
  name: string;
  description?: string;
};

export type CachedSuggestions = {
  summary: string;
  suggestions: SuggestedField[];
};

const SuggestionCache = new Map<string, CachedSuggestions>();

async function fetchDocumentSuggestions(
  url: string,
  signal: AbortSignal,
): Promise<CachedSuggestions> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
  };
  const auth = getAuthorization();
  if (auth) {
    headers.Authorization = auth;
  }
  const response = await fetch(url, {
    method: 'POST',
    headers,
    body: JSON.stringify({ mode: 'suggest' }),
    signal,
  });
  if (response.status === 401) {
    redirectToLogin();
    throw new Error('登录状态已失效');
  }
  const payload = (await response.json().catch(() => null)) as {
    code?: number;
    message?: string;
    data?: { summary?: string; suggestions?: SuggestedField[] };
  } | null;
  if (!payload || payload.code !== 0 || !payload.data?.suggestions?.length) {
    throw new Error(payload?.message || '未能自动分析推荐字段');
  }
  return {
    summary: payload.data.summary ?? '',
    suggestions: payload.data.suggestions,
  };
}

export function useDocumentSuggestions(
  docId: string,
  endpoint: string,
  active: boolean,
) {
  const [summary, setSummary] = useState('');
  const [suggestions, setSuggestions] = useState<SuggestedField[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const abortRef = useRef<AbortController | null>(null);

  const load = useCallback(
    (forceRefresh: boolean) => {
      if (!docId || !endpoint) return;
      abortRef.current?.abort();
      if (!forceRefresh) {
        const cached = SuggestionCache.get(docId);
        if (cached) {
          setSummary(cached.summary);
          setSuggestions(cached.suggestions);
          setError('');
          setLoading(false);
          return;
        }
      }
      const controller = new AbortController();
      abortRef.current = controller;
      setLoading(true);
      setError('');
      void fetchDocumentSuggestions(endpoint, controller.signal)
        .then((res) => {
          if (controller.signal.aborted) return;
          SuggestionCache.set(docId, res);
          setSummary(res.summary);
          setSuggestions(res.suggestions);
        })
        .catch((err) => {
          if (controller.signal.aborted) return;
          setError(
            err instanceof Error ? err.message : '自动推荐失败，可直接手动描述',
          );
        })
        .finally(() => {
          if (!controller.signal.aborted) {
            setLoading(false);
          }
        });
    },
    [docId, endpoint],
  );

  useEffect(() => {
    if (active) {
      load(false);
    } else {
      abortRef.current?.abort();
      abortRef.current = null;
    }
  }, [active, load]);

  useEffect(() => () => abortRef.current?.abort(), []);

  const refresh = useCallback(() => {
    load(true);
  }, [load]);

  return { summary, suggestions, loading, error, refresh };
}
