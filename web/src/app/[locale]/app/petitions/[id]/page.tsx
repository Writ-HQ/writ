import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getFormatter, getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { Pager } from "@/components/app/pager";
import { LoadError, NoAccess } from "@/components/app/states";
import { Card } from "@/components/dashboard/kit";
import { PetitionActions, PetitionLinks } from "@/components/petitions/petition-actions";
import { PetitionPill } from "@/components/petitions/petitions-table";
import { Signatures } from "@/components/petitions/signatures";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { loadTags, orProblem } from "@/lib/people/server";
import { openProblems, petitionTitle, progress } from "@/lib/petitions/petitions";
import { hasPetitions, loadSignatures } from "@/lib/petitions/server";
import { paragraphs } from "@/lib/public-api";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { deletePetition, removeSignature, setPetitionOpen, updatePetition } from "../actions";

type Props = { params: Promise<{ locale: string; id: string }>; searchParams: Promise<{ after?: string | string[] }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.petitions");
  return { title: `${t("metaTitle")} — Writ` };
}

// Read outside the component: the time is taken once per request, and lint
// keeps impure calls such as new Date() out of the render itself.
const rightNow = () => new Date();

// One petition: its text in both languages, what its page asks for, its
// links while open, and who signed.
export default async function PetitionPage({ params, searchParams }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  if (!hasPetitions(ws)) notFound();
  const ctx = { ...ws, locale };
  const role = ws.current.role;
  const t = await getTranslations("App.petitions");
  if (!can(role, "petition.read")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const got = await callApi(() =>
    ws.api.GET("/v1/tenants/{tenant_id}/petitions/{petition_id}", { params: { path: { tenant_id: ws.current.id, petition_id: id } } }),
  );
  if (!got.ok && got.status === 404) notFound();
  const petition = orProblem(got, ctx);
  if (!petition) throw new Error("petition: could not be loaded");

  const { after } = await searchParams;
  const cursor = typeof after === "string" ? after : undefined;
  const [tags, signatures] = await Promise.all([loadTags(ctx), loadSignatures(ctx, id, cursor)]);
  const format = await getFormatter();
  const zone = ws.current.timeZone;
  const manage = can(role, "petition.manage");
  const chosenTags = tags.filter((tag) => petition.tag_ids.includes(tag.id)).map((tag) => tag.name);
  const percent = progress(petition.signatures, petition.goal);
  const asks = [petition.ask_postal_code && t("asksPostalCode"), petition.ask_comment && t("asksComment")].filter(Boolean);
  const kept = new URLSearchParams(cursor ? { after: cursor } : {});

  return (
    <div>
      <Link href="/app/petitions" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3 flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-[26px] font-semibold tracking-[-0.02em]">{petitionTitle(petition, locale)}</h1>
            <PetitionPill status={petition.status} />
          </div>
          {petition.addressed_to && <p className="mt-1 text-[14px] text-muted">{t("to", { to: petition.addressed_to })}</p>}
        </div>
        <PetitionActions
          petition={petition}
          tags={tags}
          timeZone={zone}
          openProblems={openProblems(petition, rightNow())}
          can={{ edit: can(role, "petition.write"), manage }}
          actions={{ update: updatePetition, setOpen: setPetitionOpen, remove: deletePetition }}
        />
      </div>

      <div className="mt-6 grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]">
        <div className="flex flex-col gap-5">
          <Card title={t("details")}>
            <dl className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.6fr)] gap-x-4 gap-y-2 text-[13.5px]">
              <dt className="text-muted">{t("signed")}</dt>
              <dd className="tabular-nums">
                {petition.goal === null
                  ? format.number(petition.signatures)
                  : t("countOfGoal", { signed: format.number(petition.signatures), goal: format.number(petition.goal), percent: percent ?? 0 })}
              </dd>
              <dt className="text-muted">{t("closes")}</dt>
              <dd>{petition.closes_at ? format.dateTime(new Date(petition.closes_at), { dateStyle: "medium", timeStyle: "short", timeZone: zone }) : t("noClosing")}</dd>
              <dt className="text-muted">{t("pageShows")}</dt>
              <dd>{t(petition.show_count ? "countShown" : "countHidden")}</dd>
              <dt className="text-muted">{t("pageAsks")}</dt>
              <dd>{asks.length ? asks.join(", ") : t("asksNames")}</dd>
              <dt className="text-muted">{t("tags")}</dt>
              <dd>{chosenTags.length ? chosenTags.join(", ") : t("noTags")}</dd>
            </dl>
            {percent !== null && (
              <div className="mt-4 h-1.5 overflow-hidden rounded-full bg-panel" role="presentation">
                <div className="h-full rounded-full bg-ink" style={{ width: `${percent}%` }} />
              </div>
            )}
          </Card>
          {(["en", "fr"] as const).map((lang) => {
            const title = lang === "en" ? petition.title_en : petition.title_fr;
            const statement = lang === "en" ? petition.statement_en : petition.statement_fr;
            if (!title) return null;
            return (
              <Card key={lang} title={t(lang === "en" ? "textEn" : "textFr")}>
                <div lang={lang}>
                  <p className="text-[14px] font-medium">{title}</p>
                  {paragraphs(statement).map((p, i) => (
                    <p key={i} className="mt-2 text-[13.5px] leading-[1.55] whitespace-pre-line text-ink/85">
                      {p}
                    </p>
                  ))}
                  {!statement.trim() && <p className="mt-2 text-[13.5px] text-muted">{t("noStatement")}</p>}
                </div>
              </Card>
            );
          })}
          {petition.status === "open" ? (
            <Card title={t("links.title")} hint={t("links.hint")}>
              <PetitionLinks petitionKey={petition.public_key} titles={{ en: petitionTitle(petition, "en"), fr: petitionTitle(petition, "fr") }} />
            </Card>
          ) : (
            <Card title={t("links.title")}>
              <p className="text-[13.5px] text-muted">{t(petition.status === "draft" ? "links.draft" : "links.closed")}</p>
            </Card>
          )}
        </div>
        <Card
          title={t("signatures.title")}
          hint={t("signatures.hint")}
          action={
            manage &&
            petition.signatures > 0 && (
              <Link href={`/app/petitions/${petition.id}/sheet`} prefetch={false} className={buttonStyles({ size: "sm" })}>
                {t("sheet.open")}
              </Link>
            )
          }
        >
          {signatures === null ? (
            <LoadError title={t("signatures.loadError")} body={t("loadErrorBody")} />
          ) : (
            <>
              <Signatures
                petitionId={petition.id}
                signatures={signatures.data}
                timeZone={zone}
                can={{ seePeople: can(role, "person.read"), remove: manage }}
                remove={removeSignature}
              />
              <Pager className="mt-4" path={`/${locale}/app/petitions/${petition.id}`} params={kept} nextCursor={signatures.next} />
            </>
          )}
        </Card>
      </div>
    </div>
  );
}
