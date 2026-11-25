import { cva, type VariantProps } from "class-variance-authority";
import type { ButtonHTMLAttributes } from "react";
import { cn } from "@/lib/utils";

/**
 * Estados da referência visual (design/DESIGN.md):
 * normal (contorno), selected (preenchido ciano), selected-2 (preenchido
 * violeta), highlight (contorno claro com brilho), ghost (só ícone/texto).
 * "Inactive" é o estado disabled.
 */
export const buttonVariants = cva(
  "inline-flex items-center justify-center gap-1.5 rounded-lg border text-[13px] font-medium whitespace-nowrap transition-ui disabled:pointer-events-none disabled:border-line disabled:bg-transparent disabled:text-faint disabled:opacity-70",
  {
    variants: {
      variant: {
        normal: "border-line-strong bg-surface/60 text-fg hover:bg-surface-hover",
        selected: "border-transparent bg-accent text-accent-fg hover:brightness-110",
        "selected-2": "border-transparent bg-accent-2 text-accent-2-fg hover:brightness-110",
        highlight: "border-accent bg-bg/60 text-fg shadow-glow hover:bg-surface-hover",
        ghost: "border-transparent bg-transparent text-muted hover:bg-surface-hover hover:text-fg",
        danger: "border-transparent bg-danger text-white hover:brightness-110",
      },
      size: {
        sm: "h-7 px-2.5",
        md: "h-8 px-3.5",
        icon: "h-7 w-7 p-0",
      },
    },
    defaultVariants: { variant: "normal", size: "md" },
  },
);

type Props = ButtonHTMLAttributes<HTMLButtonElement> & VariantProps<typeof buttonVariants>;

export function Button({ className, variant, size, type = "button", ...props }: Props) {
  return <button type={type} className={cn(buttonVariants({ variant, size }), className)} {...props} />;
}
