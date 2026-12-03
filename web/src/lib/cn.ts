import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

/** Joins class names, the later winning where two Tailwind classes clash. */
export function cn(...inputs: ClassValue[]): string {
  return twMerge(clsx(inputs));
}
