import { Loader2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import type { ExtractionProgress } from './extract-stream';
import './workspace.css';

type Props = {
  busy: string;
  progress: ExtractionProgress | null;
  onCancel: () => void;
};

function computePercent(progress: ExtractionProgress | null): number | null {
  if (!progress || progress.total <= 1) return null;
  if (progress.stage === 'done') return 100;
  if (progress.stage === 'merging') return 95;
  if (progress.stage === 'extracting') {
    const ratio = progress.completed / progress.total;
    return Math.min(92, Math.max(5, Math.round(ratio * 90)));
  }
  return null;
}

function formatLatestRange(progress: ExtractionProgress): string {
  if (progress.start_page && progress.end_page) {
    return progress.start_page === progress.end_page
      ? `第 ${progress.start_page} 页`
      : `第 ${progress.start_page}–${progress.end_page} 页`;
  }
  if (progress.start_block && progress.end_block) {
    return progress.start_block === progress.end_block
      ? `第 ${progress.start_block} 块`
      : `第 ${progress.start_block}–${progress.end_block} 块`;
  }
  return '';
}

export function ExtractionProgressView({ busy, progress, onCancel }: Props) {
  if (busy === 'generate') {
    return (
      <div className="ex-progress-wrap" role="status" aria-live="polite">
        <div className="ex-progress-card">
          <div className="ex-progress-top">
            <Loader2 size={15} className="ex-progress-spin" />
            <span className="ex-progress-title">正在生成字段…</span>
          </div>
          <div className="ex-progress-track">
            <div className="ex-progress-fill ex-progress-indeterminate" />
          </div>
          <div className="ex-progress-actions">
            <Button
              type="button"
              variant="outline"
              className="ex-progress-cancel"
              onClick={onCancel}
            >
              取消
            </Button>
          </div>
        </div>
      </div>
    );
  }

  const percent = computePercent(progress);
  const isMapReduce = Boolean(progress && progress.total > 1);
  const latestRange =
    progress && progress.completed > 0 ? formatLatestRange(progress) : '';
  const title = progress?.message || '正在准备抽取…';

  return (
    <div className="ex-progress-wrap" role="status" aria-live="polite">
      <div className="ex-progress-card">
        <div className="ex-progress-top">
          <Loader2 size={15} className="ex-progress-spin" />
          <span className="ex-progress-title" title={title}>
            {title}
          </span>
          {percent !== null && (
            <span className="ex-progress-percent">{percent}%</span>
          )}
        </div>
        <div className="ex-progress-track">
          {percent !== null ? (
            <div
              className="ex-progress-fill"
              style={{ width: `${percent}%` }}
            />
          ) : (
            <div className="ex-progress-fill ex-progress-indeterminate" />
          )}
        </div>
        <div className="ex-progress-meta">
          {isMapReduce && progress ? (
            <>
              <span>
                分片进度 {progress.completed} / {progress.total}
              </span>
              {progress.total_blocks ? (
                <span>共 {progress.total_blocks} 个文本块</span>
              ) : null}
              {latestRange ? <span>最新完成：{latestRange}</span> : null}
              {typeof progress.found_fields === 'number' &&
              progress.found_fields > 0 ? (
                <span>已命中 {progress.found_fields} 个字段</span>
              ) : null}
            </>
          ) : progress?.total_blocks ? (
            <span>共 {progress.total_blocks} 个已解析文本块，单窗口抽取中</span>
          ) : (
            <span>正在复用文档解析产物…</span>
          )}
        </div>
        <div className="ex-progress-actions">
          <Button
            type="button"
            variant="outline"
            className="ex-progress-cancel"
            onClick={onCancel}
          >
            取消
          </Button>
        </div>
      </div>
    </div>
  );
}
