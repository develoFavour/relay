import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

// cn merges conditional class names, letting later Tailwind utilities
// override earlier ones instead of duplicating them.
export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}
