"use client";

import { useLocale, useTranslations } from "next-intl";
import { useId, useState } from "react";

import { Button } from "@/components/app/button";
import type { ActionResult } from "@/lib/actions/result";
import { cn } from "@/lib/cn";
import { fromMedia, instagramRatioOk, MAX_ALT, MAX_PICTURES, move, pictureSrc, type FormPicture, type UploadProblem } from "@/lib/posts/pictures";

export type UploadPicture = (
  locale: string,
  form: FormData,
  count: number,
) => Promise<ActionResult<{ id: string; width: number; height: number }> | { ok: false; error: "file"; problem: UploadProblem }>;

/**
 * A post's pictures: upload (JPEG or PNG), see them, describe each for
 * people who cannot see it, put them in order, take one off. Writ keeps
 * each picture without its metadata, such as where it was taken (decision
 * 0034).
 */
export function PicturesField({
  pictures,
  onChange,
  upload,
  instagram,
  error,
}: {
  pictures: FormPicture[];
  onChange: (next: FormPicture[]) => void;
  upload: UploadPicture;
  /** The post goes to Instagram: at least one picture, from 4:5 to 1.91:1. */
  instagram: boolean;
  error?: string;
}) {
  const t = useTranslations("App.postForm");
  const locale = useLocale();
  const inputId = useId();
  const [uploading, setUploading] = useState(false);
  const [problem, setProblem] = useState<UploadProblem | "failed" | null>(null);

  async function add(files: FileList | null) {
    if (!files || files.length === 0) return;
    setProblem(null);
    setUploading(true);
    let next = pictures;
    try {
      for (const file of Array.from(files)) {
        const form = new FormData();
        form.set("file", file);
        const got = await upload(locale, form, next.length);
        if (!got.ok) {
          setProblem(got.error === "file" && "problem" in got ? got.problem : got.error === "validation_failed" ? "not_picture" : "failed");
          break;
        }
        next = [...next, fromMedia(got.data)];
        onChange(next);
      }
    } catch {
      setProblem("failed");
    } finally {
      setUploading(false);
    }
  }

  const set = (i: number, alt: string) => onChange(pictures.map((p, j) => (j === i ? { ...p, alt_text: alt } : p)));

  return (
    <fieldset className="flex flex-col gap-3">
      <legend className="mb-2 text-[13px] font-medium text-ink/80">{instagram ? t("picturesRequired") : t("pictures")}</legend>
      {pictures.length > 0 && (
        <ol className="flex flex-col gap-3" aria-label={t("pictures")}>
          {pictures.map((p, i) => {
            const altId = `${inputId}-alt-${i}`;
            const length = [...p.alt_text].length;
            return (
              <li key={p.media_id} className="flex flex-col gap-3 rounded-xl p-3 ring-1 ring-line sm:flex-row">
                {/* eslint-disable-next-line @next/next/no-img-element -- a short-lived link to the workspace's own file, not an optimisable asset */}
                <img
                  src={pictureSrc(locale, p.media_id)}
                  alt={p.alt_text.trim() || t("pictureNumber", { n: i + 1 })}
                  width={p.width}
                  height={p.height}
                  className="h-32 w-32 shrink-0 rounded-lg bg-panel object-cover"
                />
                <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                  <label htmlFor={altId} className="text-[13px] font-medium text-ink/80">
                    {t("alt", { n: i + 1 })}
                  </label>
                  <textarea
                    id={altId}
                    rows={2}
                    value={p.alt_text}
                    maxLength={MAX_ALT * 2}
                    onChange={(e) => set(i, e.target.value)}
                    aria-describedby={`${altId}-hint`}
                    className="w-full rounded-lg bg-white px-3 py-2 text-[14px] ring-1 ring-line focus:ring-2 focus:ring-ink focus:outline-none"
                  />
                  <p id={`${altId}-hint`} className={cn("text-[12px]", length > MAX_ALT ? "text-bad" : "text-muted")}>
                    {t("altHint", { count: length, max: MAX_ALT })}
                  </p>
                  {instagram && !instagramRatioOk(p) && <p className="text-[12.5px] text-bad">{t("errors.ratio")}</p>}
                  <div className="flex flex-wrap gap-2">
                    <Button size="sm" disabled={i === 0} onClick={() => onChange(move(pictures, i, i - 1))} aria-label={t("moveUpLabel", { n: i + 1 })}>
                      {t("moveUp")}
                    </Button>
                    <Button
                      size="sm"
                      disabled={i === pictures.length - 1}
                      onClick={() => onChange(move(pictures, i, i + 1))}
                      aria-label={t("moveDownLabel", { n: i + 1 })}
                    >
                      {t("moveDown")}
                    </Button>
                    <Button size="sm" onClick={() => onChange(pictures.filter((_, j) => j !== i))} aria-label={t("removeLabel", { n: i + 1 })}>
                      {t("remove")}
                    </Button>
                  </div>
                </div>
              </li>
            );
          })}
        </ol>
      )}
      {pictures.length < MAX_PICTURES && (
        <div>
          <label
            htmlFor={inputId}
            className={cn(
              "inline-flex cursor-pointer items-center rounded-lg px-3 py-2 text-[13.5px] font-medium ring-1 ring-line hover:bg-panel focus-within:ring-2 focus-within:ring-ink",
              uploading && "cursor-wait opacity-60",
            )}
          >
            {uploading ? t("uploading") : t("addPictures")}
            <input
              id={inputId}
              type="file"
              accept="image/jpeg,image/png"
              multiple
              disabled={uploading}
              className="sr-only"
              onChange={(e) => {
                void add(e.target.files);
                e.target.value = "";
              }}
            />
          </label>
        </div>
      )}
      <p className="text-[12.5px] text-muted" aria-live="polite">
        {problem ? <span className="text-bad">{t(`uploadErrors.${problem}`)}</span> : instagram ? t("picturesHintInstagram") : t("picturesHint")}
      </p>
      {error && <p className="text-[12.5px] text-bad">{error}</p>}
    </fieldset>
  );
}
