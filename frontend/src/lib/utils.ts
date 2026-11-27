import { clsx, type ClassValue } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";

// Tamanhos de fonte próprios (index.css): sem isto o tailwind-merge os toma por cor de texto.
const twMerge = extendTailwindMerge({ extend: { theme: { text: ["3xs", "2xs", "ui"] } } });

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}
