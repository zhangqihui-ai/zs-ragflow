import { useId, useRef, useLayoutEffect } from "react";

export function useDialogDropdown(maxHeight?: number) {
  const id = useId();
  const trigger = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const button = trigger.current!;
    const menu = panel.current!;
    const host = button.ownerDocument.defaultView!;
    menu.popover = "auto";
    button.popoverTargetElement = menu;
    function position() {
      const rect = button.getBoundingClientRect();
      const above = rect.top;
      const below = host.innerHeight - rect.bottom;
      const up = below < (maxHeight ? maxHeight + 12 : 240) && above > below;
      menu.style.width = rect.width + "px";
      menu.style.left = rect.left + "px";
      menu.style.top = up ? "auto" : rect.bottom + 4 + "px";
      menu.style.bottom = up ? host.innerHeight - rect.top + 4 + "px" : "auto";
      menu.style.maxHeight = Math.min(maxHeight ?? 288, (up ? above : below) - 12) + "px";
    }
    const observer = new ResizeObserver(() => {
      if (menu.matches(":popover-open")) position();
    });
    observer.observe(button);
    menu.addEventListener("beforetoggle", position);
    host.addEventListener("resize", position);
    return () => {
      observer.disconnect();
      menu.removeEventListener("beforetoggle", position);
      host.removeEventListener("resize", position);
    };
  }, [maxHeight]);
  function close() {
    panel.current?.hidePopover();
    trigger.current?.focus();
  }
  return { id, trigger, panel, close };
}
