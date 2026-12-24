"use client";

import { useLocale, useTranslations } from "next-intl";
import { useId, useState } from "react";

import { Button } from "@/components/app/button";
import { Textarea } from "@/components/app/field";
import { useRouter } from "@/i18n/navigation";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { examples, QUESTION_MAX } from "@/lib/ask/ask";

/**
 * Where a question is written. A new one opens its conversation's page;
 * a further one stays on it. Enter asks, Shift and Enter starts a line.
 */
export function AskBox({
  conversationId,
  busy = false,
  ask,
}: {
  conversationId: string | null;
  /** The last question is still being answered. */
  busy?: boolean;
  ask: (locale: string, conversationId: string | null, question: string) => Promise<ActionResult<string>>;
}) {
  const t = useTranslations("App.ask");
  const locale = useLocale();
  const router = useRouter();
  const id = useId();
  const asking = useAction(ask);
  const [question, setQuestion] = useState("");
  const [opening, setOpening] = useState(false);
  const ready = question.trim() !== "" && !busy && !asking.pending && !opening;

  const submit = async () => {
    if (!ready) return;
    const result = await asking.run([locale, conversationId, question], undefined, {
      assistant_off: t("offShort"),
      provider_not_configured: t("notConfigured"),
      conflict: t("busy"),
      rate_limited: t("tooMany"),
    });
    if (!result.ok) return;
    if (conversationId === null) {
      setOpening(true);
      router.push(`/app/ask/${result.data}`);
    } else setQuestion("");
  };

  return (
    <div>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <label htmlFor={id} className="text-[15px] font-medium">
          {conversationId === null ? t("label") : t("followUp")}
        </label>
        <Textarea
          id={id}
          className="mt-2"
          rows={conversationId === null ? 3 : 2}
          maxLength={QUESTION_MAX}
          value={question}
          placeholder={conversationId === null ? t("placeholder") : t("followUpPlaceholder")}
          onChange={(e) => setQuestion(e.target.value)}
          onKeyDown={(e) => {
            if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing) return;
            e.preventDefault();
            void submit();
          }}
        />
        <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
          <p className="text-[13.5px] text-muted">{t("private")}</p>
          <Button type="submit" variant="primary" disabled={!ready} pending={asking.pending || opening}>
            {t("ask")}
          </Button>
        </div>
      </form>
      {conversationId === null && (
        <div className="mt-5">
          <p className="text-[13.5px] text-muted">{t("tryOne")}</p>
          <ul className="mt-2 flex flex-wrap gap-2">
            {examples.map((key) => (
              <li key={key}>
                <button
                  type="button"
                  className="press rounded-full px-3 py-1.5 text-left text-[14px] text-ink/75 ring-1 ring-line hover:bg-panel hover:text-ink"
                  onClick={() => {
                    setQuestion(t(`examples.${key}`));
                    document.getElementById(id)?.focus();
                  }}
                >
                  {t(`examples.${key}`)}
                </button>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
