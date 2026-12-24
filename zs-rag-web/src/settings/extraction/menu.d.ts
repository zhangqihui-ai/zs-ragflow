declare module '@/components/ui/dropdown-menu' {
  import type { ComponentType, HTMLAttributes, PropsWithChildren } from 'react';
  type Styled = PropsWithChildren<{ className?: string }>;
  export const DropdownMenu: ComponentType<
    PropsWithChildren<{ modal?: boolean; open?: boolean; onOpenChange?: (open: boolean) => void }>
  >;
  export const DropdownMenuTrigger: ComponentType<Styled & { title?: string; asChild?: boolean }>;
  export const DropdownMenuContent: ComponentType<
    Styled & { align: 'start' | 'end'; onCloseAutoFocus?: (event: Event) => void }
  >;
  export const DropdownMenuItem: ComponentType<
    Styled & { onSelect: () => void; disabled?: boolean; title?: string }
  >;
  export const DropdownMenuSub: ComponentType<PropsWithChildren>;
  export const DropdownMenuPortal: ComponentType<PropsWithChildren>;
  export const DropdownMenuSubTrigger: ComponentType<HTMLAttributes<HTMLDivElement>>;
  export const DropdownMenuSubContent: ComponentType<Styled>;
}

declare module '@/components/ui/dialog' {
  import type { ComponentType, PropsWithChildren } from 'react';
  type Styled = PropsWithChildren<{ className?: string }>;
  export const Dialog: ComponentType<
    PropsWithChildren<{
      open?: boolean;
      onOpenChange?: (open: boolean) => void;
    }>
  >;
  export const DialogContent: ComponentType<Styled>;
  export const DialogTitle: ComponentType<Styled>;
  export const DialogDescription: ComponentType<Styled>;
}
