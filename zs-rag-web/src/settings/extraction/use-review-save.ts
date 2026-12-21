import { useEffect, useRef, useState } from 'react';

type ReviewResult = {
  revision?: string;
  fields: {
    name: string;
    value: unknown;
    resolved?: boolean;
    details?: { name: string; resolved?: boolean }[];
  }[];
};
type SaveRequest = {
  review_status: string;
  result: ReviewResult;
};
type SaveResponse = {
  data: { code: number; message?: string; data?: { result?: ReviewResult } };
};

// Keep only the newest waiting snapshot. Each snapshot contains every field,
// so a later edit also includes all preceding edits.
export function useReviewSave(
  id: string,
  write: (id: string, request: SaveRequest) => Promise<SaveResponse>,
  onReview: (status: string) => void,
) {
  const revision = useRef<string>();
  const waiting = useRef<SaveRequest>();
  const writing = useRef(false);
  const [status, setStatus] = useState<'idle' | 'saving' | 'saved' | 'failed'>(
    'idle',
  );
  const [error, setError] = useState('');
  const [transitioning, setTransitioning] = useState(false);

  function bind(result: ReviewResult) {
    revision.current = result.revision;
    setStatus('idle');
    setError('');
  }

  async function flush() {
    if (writing.current || !waiting.current) return;
    writing.current = true;
    setStatus('saving');
    setError('');
    try {
      while (waiting.current) {
        const next: SaveRequest = waiting.current;
        next.result.revision = revision.current;
        const { data } = await write(id, next);
        const saved = data?.data?.result;
        if (data?.code !== 0 || !saved?.revision) {
          throw new Error(data?.message || '保存校对结果失败');
        }
        revision.current = saved.revision;
        if (waiting.current === next) {
          waiting.current = undefined;
          onReview(next.review_status);
        }
      }
      setStatus('saved');
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '保存校对结果失败');
      setStatus('failed');
    } finally {
      writing.current = false;
      setTransitioning(false);
    }
  }

  function save(result: ReviewResult, review: string, transition = false) {
    waiting.current = {
      review_status: review,
      result: {
        fields: result.fields.map(({ name, value, resolved, details }) => ({
          name,
          value,
          resolved,
          details: details
            ?.filter((d) => d.resolved)
            .map((d) => ({ name: d.name, resolved: true })),
        })),
      },
    };
    setTransitioning(transition);
    void flush();
  }

  function retry() {
    if (waiting.current) setTransitioning(true);
    void flush();
  }

  const unsaved = status === 'saving' || status === 'failed';
  useEffect(() => {
    if (!unsaved) return;
    function warn(event: BeforeUnloadEvent) {
      event.preventDefault();
      event.returnValue = true;
    }
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [unsaved]);

  return { bind, save, retry, unsaved, status, transitioning, error };
}
