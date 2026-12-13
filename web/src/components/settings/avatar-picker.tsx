"use client";

import { useLocale, useTranslations } from "next-intl";
import { useState, type KeyboardEvent } from "react";

import { Button } from "@/components/app/button";
import { Dialog } from "@/components/app/dialog";
import type { Account } from "@/components/dashboard/account";
import { AccountAvatar, FaceAvatar } from "@/components/dashboard/account-avatar";
import { CHARACTERS, MEN, packOf, WOMEN } from "@/components/dashboard/avatars";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { cn } from "@/lib/cn";

type Choose = (locale: string, avatar: string | null) => Promise<ActionResult>;

const TABS = [
  { key: "women", faces: WOMEN },
  { key: "men", faces: MEN },
  { key: "characters", faces: CHARACTERS },
] as const;
type Tab = (typeof TABS)[number]["key"];

const tabOf = (id: string): Tab => TABS.find((t) => t.faces.includes(id))?.key ?? "women";

/**
 * The person's face, and a window to choose another (decision 0073):
 * women, men and characters, any of which anyone may choose, or back to the
 * face Writ picked for them.
 */
export function AvatarPicker({ account, choose }: { account: Account; choose: Choose }) {
  const t = useTranslations("App.profile.avatar");
  const locale = useLocale();
  const { run, pending } = useAction(choose);
  const [open, setOpen] = useState(false);
  const [picked, setPicked] = useState<string | null>(account.chosen);
  const [tab, setTab] = useState<Tab>(tabOf(account.face.avatar));

  const show = (next: boolean) => {
    if (next) {
      setPicked(account.chosen);
      setTab(tabOf(account.face.avatar));
    }
    setOpen(next);
  };

  const save = async () => {
    const result = await run([locale, picked], t("saved"));
    if (result.ok) setOpen(false);
  };

  const faces = TABS.find((x) => x.key === tab)!.faces;
  // People keep the pale background picked for this person; other packs bring their own.
  const faceFor = (id: string) => (packOf(id) === "profiles" ? { avatar: id, tint: account.face.tint ?? "#e6d3c3" } : { avatar: id });

  // Arrow keys move between tabs, as a tab list should.
  const onTabKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const i = TABS.findIndex((x) => x.key === tab);
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (!step) return;
    e.preventDefault();
    const next = TABS[(i + step + TABS.length) % TABS.length]!.key;
    setTab(next);
    document.getElementById(`avatar-tab-${next}`)?.focus();
  };

  return (
    <>
      <button
        type="button"
        onClick={() => show(true)}
        data-avatar-open
        className="group relative shrink-0 rounded-full focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink"
      >
        <AccountAvatar account={account} className="size-14" />
        <span className="absolute -right-1 -bottom-1 rounded-full bg-white px-1.5 py-0.5 text-[11.5px] font-medium shadow ring-1 ring-line group-hover:bg-ink group-hover:text-white">
          {t("edit")}
        </span>
        <span className="sr-only">{t("open")}</span>
      </button>

      <Dialog open={open} onOpenChange={show} title={t("title")} description={t("body")} className="max-w-2xl">
        <div data-avatar-picker className="mt-4">
          <div className="flex items-center gap-4">
            <FaceAvatar face={picked ? faceFor(picked) : account.face} name={account.name || account.email} className="size-16" />
            <div className="min-w-0 text-[14.5px]">
              <p className="font-medium">{picked === null ? t("isDefault") : t("isChosen")}</p>
            </div>
          </div>

          <div role="tablist" aria-label={t("title")} onKeyDown={onTabKey} className="mt-5 flex gap-1 border-b border-line">
            {TABS.map((x) => (
              <button
                key={x.key}
                id={`avatar-tab-${x.key}`}
                type="button"
                role="tab"
                aria-selected={tab === x.key}
                aria-controls="avatar-faces"
                tabIndex={tab === x.key ? 0 : -1}
                data-avatar-tab={x.key}
                onClick={() => setTab(x.key)}
                className={cn(
                  "-mb-px border-b-2 px-3 py-2 text-[14.5px] font-medium",
                  tab === x.key ? "border-ink text-ink" : "border-transparent text-muted hover:text-ink",
                )}
              >
                {t(`tabs.${x.key}`)} <span className="text-muted">{x.faces.length}</span>
              </button>
            ))}
          </div>

          <div
            id="avatar-faces"
            role="radiogroup"
            aria-labelledby={`avatar-tab-${tab}`}
            className="mt-4 grid max-h-[46vh] grid-cols-5 gap-2 overflow-y-auto p-1 sm:grid-cols-8"
          >
            {faces.map((id, i) => (
              <button
                key={id}
                type="button"
                role="radio"
                aria-checked={picked === id}
                aria-label={t("face", { n: i + 1 })}
                data-avatar-choice={id}
                onClick={() => setPicked(id)}
                className={cn(
                  "flex aspect-square items-center justify-center rounded-full p-0.5 ring-2 transition-shadow focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ink",
                  picked === id ? "ring-ink" : "ring-transparent hover:ring-line",
                )}
              >
                <FaceAvatar face={faceFor(id)} name={id} className="size-full" />
              </button>
            ))}
          </div>

          <div className="mt-5 flex flex-wrap items-center justify-between gap-3">
            <button
              type="button"
              data-avatar-default
              onClick={() => setPicked(null)}
              disabled={picked === null}
              className="text-[14.5px] font-medium text-muted underline-offset-2 hover:text-ink hover:underline disabled:no-underline disabled:opacity-50"
            >
              {t("useDefault")}
            </button>
            <div className="flex gap-2">
              <Button variant="secondary" size="sm" onClick={() => setOpen(false)}>
                {t("cancel")}
              </Button>
              <Button variant="primary" size="sm" pending={pending} onClick={save} disabled={picked === account.chosen} data-avatar-save>
                {t("save")}
              </Button>
            </div>
          </div>
        </div>
      </Dialog>
    </>
  );
}
