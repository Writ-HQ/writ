import { useTranslations } from "next-intl";

import { Spinner } from "@/components/app/button";
import { Plan, type PlanSetup } from "@/components/ask/plan";
import { Link } from "@/i18n/navigation";
import { blocksOf, caseNumber, recordHref, type AskMessage, type AskRecord, type Piece } from "@/lib/ask/ask";

/** One question and its answer, or how far the answer has got. */
export function Exchange({ message, conversationId, plans }: { message: AskMessage; conversationId: string; plans: PlanSetup }) {
  const t = useTranslations("App.ask");
  const pending = message.status === "pending";
  return (
    <article className="flex flex-col gap-3">
      <h2 className="max-w-[85%] self-end rounded-2xl bg-panel px-4 py-2.5 text-[15px] leading-[1.55] font-normal whitespace-pre-wrap">
        <span className="sr-only">{t("youAsked")} </span>
        {message.question}
      </h2>
      <div aria-live="polite" className="flex flex-col gap-3">
        {(pending || message.steps.length > 0) && (
          <ul aria-label={t("stepsLabel")} className="flex flex-col gap-1 text-[14px] text-muted">
            {message.steps.map((s, i) => (
              <li key={i} className="flex items-center gap-2">
                <svg viewBox="0 0 16 16" className="size-3.5 shrink-0" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true">
                  <path d="M3.5 8.5l3 3 6-7" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
                {t(`steps.${s.kind}`, { found: s.found })}
              </li>
            ))}
            {pending && (
              <li className="flex items-center gap-2">
                <Spinner className="shrink-0" />
                {t("working")}
              </li>
            )}
          </ul>
        )}
        {message.status === "answered" && <Answer message={message} />}
        {message.plan && <Plan plan={message.plan} conversationId={conversationId} messageId={message.id} setup={plans} />}
        {message.status === "failed" && <p className="text-[15px]">{t("failed")}</p>}
        {message.status === "over_allowance" && <p className="text-[15px]">{t("overAllowance")}</p>}
      </div>
    </article>
  );
}

function Answer({ message }: { message: AskMessage }) {
  const t = useTranslations("App.ask");
  return (
    <div className="flex flex-col gap-3 text-[15.5px] leading-[1.6]">
      {blocksOf(message.answer, message.records).map((b, i) =>
        b.kind === "text" ? (
          <p key={i}>
            <Pieces pieces={b.pieces} />
          </p>
        ) : (
          <ul key={i} className="flex list-disc flex-col gap-1.5 pl-5">
            {b.items.map((pieces, j) => (
              <li key={j}>
                <Pieces pieces={pieces} />
              </li>
            ))}
          </ul>
        ),
      )}
      <p className="text-[13px] text-muted">{t("byAI")}</p>
    </div>
  );
}

function Pieces({ pieces }: { pieces: Piece[] }) {
  return pieces.map((p, i) => ("record" in p ? <RecordLink key={i} record={p.record} /> : <span key={i}>{p.text}</span>));
}

function RecordLink({ record }: { record: AskRecord }) {
  const t = useTranslations("App.ask");
  const name = record.label || t("unnamed");
  return (
    <Link href={recordHref(record)} className="font-medium text-accent underline-offset-2 hover:underline">
      {record.kind === "case" ? t("case", { number: caseNumber(record), summary: name }) : name}
    </Link>
  );
}
