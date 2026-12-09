"use client";

import { buttonStyles } from "@/components/app/button";

// Opens the browser's print dialog, where the report is printed or saved
// as one PDF file. The title becomes the file's suggested name.
export function PrintReport({ label, fileName }: { label: string; fileName: string }) {
  return (
    <button
      type="button"
      className={buttonStyles({ variant: "primary" })}
      onClick={() => {
        const before = document.title;
        document.title = fileName;
        window.print();
        document.title = before;
      }}
    >
      {label}
    </button>
  );
}
