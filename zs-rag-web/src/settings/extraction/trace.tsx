import { LocateFixed } from 'lucide-react';
import { useLayoutEffect, useRef, type MouseEvent } from 'react';
import { Grades, hasConflict, type FieldResult, type Source } from './review';

type Props = {
  field: FieldResult;
  locked: boolean;
  active: boolean;
  onLocate: (source: Source) => void;
  onChoose: (value: unknown, member?: string) => void;
  target?: Source;
};

function label(value: unknown) {
  return typeof value === 'string' ? value : JSON.stringify(value);
}

function Citation({
  entry,
  onLocate,
  target,
}: {
  entry: FieldResult;
  onLocate: Props['onLocate'];
  target?: Source;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const selected = Boolean(target && target === entry.source);
  useLayoutEffect(() => {
    if (!selected) return;
    const frame = requestAnimationFrame(() =>
      ref.current?.scrollIntoView({ block: 'center' }),
    );
    return () => cancelAnimationFrame(frame);
  }, [selected, target]);
  function locate() {
    if (entry.source) onLocate(entry.source);
  }
  if (!entry.source && !entry.match) return null;
  const grade = entry.match ?? 'unverified';
  return (
    <div ref={ref} className="ex-cite" data-current={selected}>
      <span data-grade={grade} title="表示引文与解析原文的匹配程度">
        {Grades[grade]}
      </span>
      {entry.source && (
        <button type="button" onClick={locate}>
          <LocateFixed size={12} />
          {entry.source.page ? '第 ' + entry.source.page + ' 页' : '定位原文'}
        </button>
      )}
      {entry.quote && (
        <div className="ex-quote">
          {grade === 'unverified' ? '参考原文：' : ''}
          {entry.quote}
        </div>
      )}
    </div>
  );
}

function Alternatives({
  entry,
  props,
  member,
}: {
  entry: FieldResult;
  props: Props;
  member?: string;
}) {
  const options = entry.candidates;
  if (!options?.length) return null;
  function select(event: MouseEvent<HTMLButtonElement>) {
    const choice = options?.[Number(event.currentTarget.value)];
    if (!choice) return;
    const value =
      member === undefined
        ? choice.value
        : { ...(props.field.value as object), [member]: choice.value };
    props.onChoose(value, member);
    if (choice.source) props.onLocate(choice.source);
  }
  return (
    <div className="ex-choices">
      <strong>
        {entry.resolved ? '已核对' : '候选值冲突'} · {options.length} 个取值
      </strong>
      {options.map((option, i) => {
        const current = Object.is(entry.value, option.value);
        return (
          <div className="ex-choice" key={i}>
            <div>
              <b>{label(option.value)}</b>
              {current && (
                <small>{entry.resolved ? '已选用' : '当前推荐'}</small>
              )}
              {!props.locked && !(entry.resolved && current) && (
                <button type="button" value={i} onClick={select}>
                  {current ? '确认选用' : '选用'}
                </button>
              )}
            </div>
            {(option.pages?.length ?? 0) > 1 && (
              <small>出现于第 {option.pages?.join('、')} 页</small>
            )}
            <Citation
              entry={option}
              onLocate={props.onLocate}
              target={props.target}
            />
          </div>
        );
      })}
    </div>
  );
}

function stop(event: MouseEvent) {
  event.stopPropagation();
}

export function FieldTrace(props: Props) {
  const { field, active, target, onLocate } = props;
  const list = field.details ?? [];
  const conflict = hasConflict(field);
  return (
    <>
      {conflict && !active && (
        <span className="ex-warning ex-conflict">存在冲突 · 点击核对</span>
      )}
      {active && (
        <div className="ex-trace" onClick={stop}>
          {(!field.candidates?.some((c) => Object.is(c.value, field.value)) ||
            target === field.source) && (
            <Citation entry={field} onLocate={onLocate} target={target} />
          )}
          <Alternatives entry={field} props={props} />
          {list.length > 0 && (
            <details
              key={target?.index}
              open={
                Boolean(
                  target &&
                  list.some(
                    (d) =>
                      d.source === target ||
                      d.candidates?.some((c) => c.source === target),
                  ),
                ) || conflict
              }
            >
              <summary>
                {Array.isArray(field.value) ? '逐条溯源' : '子字段依据'} ·{' '}
                {list.length}
              </summary>
              {list.map((d, i) => (
                <div key={i} className="ex-detail">
                  <b>{d.name || '第 ' + (i + 1) + ' 项'}</b>　{label(d.value)}
                  <Citation entry={d} onLocate={onLocate} target={target} />
                  <Alternatives entry={d} props={props} member={d.name} />
                </div>
              ))}
            </details>
          )}
        </div>
      )}
      {field.explanation && (
        <details className="ex-details">
          <summary>抽取说明</summary>
          {field.explanation}
        </details>
      )}
    </>
  );
}

export function EmptyExtraction({ onConfigure }: { onConfigure: () => void }) {
  return (
    <div className="ex-empty" role="status">
      <strong>未找到匹配的内容</strong>
      <p>请检查文档内容，或调整字段和抽取要求后重新运行。</p>
      <button type="button" onClick={onConfigure}>
        修改抽取配置
      </button>
    </div>
  );
}
