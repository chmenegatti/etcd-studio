import { Switch as RadixSwitch } from "radix-ui";
import { cn } from "@/lib/utils";

interface Props {
  checked: boolean;
  onCheckedChange: (v: boolean) => void;
  label: string;
  id?: string;
  disabled?: boolean;
  [data: `data-${string}`]: unknown;
}

/** Toggle ON/OFF em pílula. */
export function Switch({ checked, onCheckedChange, label, id, disabled, ...rest }: Props) {
  return (
    <RadixSwitch.Root
      {...rest}
      id={id}
      disabled={disabled}
      checked={checked}
      onCheckedChange={onCheckedChange}
      aria-label={label}
      className={cn(
        "relative h-6 w-11 shrink-0 rounded-full border transition-ui",
        checked ? "border-transparent bg-accent-gradient" : "border-line-strong bg-track/60",
        disabled && "cursor-not-allowed opacity-50",
      )}
    >
      <RadixSwitch.Thumb
        className={cn(
          "block h-5 w-5 translate-x-0.5 rounded-full bg-white shadow transition-ui",
          checked && "translate-x-[21px]",
        )}
      />
    </RadixSwitch.Root>
  );
}
