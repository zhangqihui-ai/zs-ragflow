import { ChevronLeft, ChevronRight } from "lucide-react";
import { type MouseEvent, type ChangeEvent, type FormEvent, useState } from "react";
import "./pagination.css";

const NumberFormat = new Intl.NumberFormat("zh-CN");
const WorkspaceSizes = [10, 20, 50, 100];

export function useWorkspacePagination(scope: "members" | "department" | "audit") {
  const key = "zs.pageSize." + scope;
  const [page, setPage] = useState(1);
  const [pageSize, setSize] = useState(() => {
    const saved = Number(localStorage.getItem(key));
    return WorkspaceSizes.includes(saved) ? saved : 20;
  });
  function onSizeChange(size: number) {
    setSize(size);
    localStorage.setItem(key, String(size));
  }
  return { page, setPage, pageSize, sizes: WorkspaceSizes, onSizeChange };
}

function pageNumbers(page: number, count: number) {
  if (count <= 7) return Array.from({ length: count }, (_, i) => i + 1);
  if (page <= 4) return [1, 2, 3, 4, 5, 0, count];
  if (page >= count - 3) return [1, 0, count - 4, count - 3, count - 2, count - 1, count];
  return [1, 0, page - 1, page, page + 1, 0, count];
}

export function Pagination({
  page,
  total,
  pageSize,
  setPage,
  sizes,
  onSizeChange,
  disabled = false,
  numbered = false,
  unit = "条",
}: {
  page: number;
  total: number;
  pageSize: number;
  setPage: (page: number) => void;
  sizes?: number[];
  onSizeChange?: (size: number) => void;
  disabled?: boolean;
  numbered?: boolean;
  unit?: string;
}) {
  const count = Math.max(1, Math.ceil(total / pageSize));
  function selectPage(e: MouseEvent<HTMLButtonElement>) {
    setPage(Number(e.currentTarget.value));
  }
  function previous() {
    setPage(page - 1);
  }
  function next() {
    setPage(page + 1);
  }
  function jump(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const target = Number(new FormData(event.currentTarget).get("page"));
    if (!disabled && Number.isSafeInteger(target) && target > 0 && target <= count) setPage(target);
  }
  function resize(event: ChangeEvent<HTMLSelectElement>) {
    onSizeChange?.(Number(event.target.value));
    setPage(1);
  }
  const current = (
    <form key={page} onSubmit={jump}>
      <input
        aria-current="page"
        aria-label="跳转页码"
        title="输入页码，按回车跳转"
        name="page"
        type="number"
        min="1"
        max={count}
        defaultValue={page}
        disabled={disabled}
        required
      />
      {count > 1 && <span> / {count}</span>}
    </form>
  );
  return (
    <footer className="dataset-pagination" data-numbered={numbered} aria-label="分页">
      <span aria-live="polite">
        总共 {NumberFormat.format(total)} {unit}
      </span>
      <button type="button" aria-label="上一页" disabled={disabled || page <= 1} onClick={previous}>
        <ChevronLeft size={16} />
      </button>
      {numbered
        ? pageNumbers(page, count).map((n, i) =>
            n === page ? (
              current
            ) : n === 0 ? (
              <span className="page-neighbor" key={"gap" + i}>
                …
              </span>
            ) : (
              <button
                type="button"
                className="page-neighbor"
                key={n}
                aria-label={"第 " + n + " 页"}
                disabled={disabled}
                value={n}
                onClick={selectPage}
              >
                {n}
              </button>
            ),
          )
        : current}
      <button type="button" aria-label="下一页" disabled={disabled || page >= count} onClick={next}>
        <ChevronRight size={16} />
      </button>
      {sizes && onSizeChange ? (
        <select aria-label="每页条数" value={pageSize} onChange={resize} disabled={disabled}>
          {sizes.map((size) => (
            <option key={size} value={size}>
              {size}条/页
            </option>
          ))}
        </select>
      ) : (
        <span>{pageSize}条/页</span>
      )}
    </footer>
  );
}
