import { Skeleton } from "@/components/app/states";

// Shown inside the shell while a section's data loads.
export default function Loading() {
  return (
    <div aria-busy="true">
      <Skeleton className="h-8 w-48" />
      <Skeleton className="mt-3 h-4 w-80 max-w-full" />
      <Skeleton className="mt-8 h-64 w-full rounded-[20px]" />
    </div>
  );
}
