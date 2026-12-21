import { getAuthorization, redirectToLogin } from '../authorization';

export type ExtractionProgress = {
  stage: 'preparing' | 'extracting' | 'merging' | 'done';
  message: string;
  completed: number;
  total: number;
  window_index?: number;
  start_page?: number;
  end_page?: number;
  start_block?: number;
  end_block?: number;
  total_blocks?: number;
  found_fields?: number;
};

type StreamEvent<T> =
  | { type: 'progress'; progress: ExtractionProgress }
  | { type: 'result'; code?: number; data: T }
  | { type: 'error'; code?: number; message?: string };

export async function extractDocumentStream<T = unknown>(
  url: string,
  body: Record<string, unknown>,
  signal: AbortSignal,
  onProgress?: (progress: ExtractionProgress) => void,
): Promise<{ data: { code: number; data?: T; message?: string } }> {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    Accept: 'text/event-stream',
  };
  const auth = getAuthorization();
  if (auth) {
    headers.Authorization = auth;
  }

  const response = await fetch(url, {
    method: 'POST',
    headers,
    body: JSON.stringify({ ...body, stream: true }),
    signal,
  });

  if (response.status === 401) {
    redirectToLogin();
    throw new Error('登录状态已失效，请重新登录');
  }

  const contentType = response.headers.get('content-type') ?? '';
  if (!contentType.includes('text/event-stream')) {
    const json = (await response.json().catch(() => null)) as {
      code?: number;
      data?: T;
      message?: string;
    } | null;
    if (!json) {
      throw new Error(`抽取请求失败（HTTP ${response.status}）`);
    }
    return {
      data: {
        code: json.code ?? (response.ok ? 0 : response.status),
        data: json.data,
        message: json.message,
      },
    };
  }

  if (!response.body) {
    throw new Error('无法读取抽取进度流');
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let finalResponse: { code: number; data?: T; message?: string } | null = null;

  const processFrame = (frame: string) => {
    const dataLines: string[] = [];
    for (const rawLine of frame.split(/\r?\n/)) {
      if (rawLine.startsWith('data:')) {
        dataLines.push(rawLine.slice(5).trimStart());
      }
    }
    if (dataLines.length === 0) return;
    const rawJson = dataLines.join('\n');
    let event: StreamEvent<T>;
    try {
      event = JSON.parse(rawJson) as StreamEvent<T>;
    } catch {
      return;
    }
    if (event.type === 'progress' && event.progress) {
      onProgress?.(event.progress);
    } else if (event.type === 'result') {
      finalResponse = {
        code: event.code ?? 0,
        data: event.data,
      };
    } else if (event.type === 'error') {
      finalResponse = {
        code: event.code ?? 102,
        message: event.message || '抽取失败',
      };
    }
  };

  try {
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const parts = buffer.split(/\r?\n\r?\n/);
      buffer = parts.pop() ?? '';
      for (const frame of parts) {
        processFrame(frame);
      }
    }
    buffer += decoder.decode();
    if (buffer.trim()) {
      processFrame(buffer);
    }
  } finally {
    reader.releaseLock();
  }

  if (!finalResponse) {
    throw new Error('抽取连接中断，未收到最终结果');
  }
  return { data: finalResponse };
}
