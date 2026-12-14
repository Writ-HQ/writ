import { useTranslations } from "next-intl";

import { WritMark } from "@/components/ui/logo";

import { Container, SectionTitle } from "./container";

// How Writ compares with what teams use today: a table on a pale panel,
// Writ's column standing out in a dark slate gradient (the section above
// uses every pastel sky). A real table, so screen
// readers announce each row and column; each mark carries its word.
// The claims about the other columns are general ("Sometimes" where some
// products do it), and the note under the table says so.

type Mark = "yes" | "some" | "no";
type Row = "oneplace" | "consent" | "bilingual" | "canada" | "access" | "apart";

// Spreadsheets and email, general CRMs, Writ.
const ROWS: { key: Row; marks: [Mark, Mark, Mark] }[] = [
  { key: "oneplace", marks: ["no", "some", "yes"] },
  { key: "consent", marks: ["no", "some", "yes"] },
  { key: "bilingual", marks: ["no", "some", "yes"] },
  { key: "canada", marks: ["some", "some", "yes"] },
  { key: "access", marks: ["no", "no", "yes"] },
  { key: "apart", marks: ["no", "no", "yes"] },
];

export function Compare() {
  const t = useTranslations("Landing.compare");
  return (
    <section id="compare" className="pb-24 lg:pb-32">
      <Container>
        <div className="mx-auto max-w-[720px] text-center">
          <p className="text-sm font-medium text-ink/55">{t("eyebrow")}</p>
          <SectionTitle className="mt-4">{t("title")}</SectionTitle>
          <p className="mx-auto mt-5 max-w-[560px] text-base leading-[22px] text-ink/70">{t("sub")}</p>
        </div>

        <div className="mx-auto mt-14 max-w-[1040px] rounded-3xl bg-[#f5f6f7] px-3 py-3 sm:px-6">
          <div className="relative">
            {/* Writ's column, behind the table: as wide as its last column. */}
            <div
              aria-hidden="true"
              className="absolute inset-y-0 right-0 w-[19%] rounded-[18px] bg-[linear-gradient(180deg,#3b4650_0%,#1b2229_55%,#0d0d0d_100%)] shadow-[0_12px_28px_-14px_rgb(0_0_0/0.45)] sm:w-[20%]"
            />
            <table className="relative w-full table-fixed border-collapse">
              <caption className="sr-only">{t("caption")}</caption>
              <colgroup>
                <col className="w-[43%] sm:w-[40%]" />
                <col className="w-[19%] sm:w-[20%]" />
                <col className="w-[19%] sm:w-[20%]" />
                <col className="w-[19%] sm:w-[20%]" />
              </colgroup>
              <thead>
                <tr>
                  <th scope="col" className="sr-only">
                    {t("feature")}
                  </th>
                  <th scope="col" className={`${head} text-ink`}>
                    {t("sheets")}
                  </th>
                  <th scope="col" className={`${head} text-ink`}>
                    {t("crms")}
                  </th>
                  <th scope="col" className={`${head} text-white`}>
                    <WritMark withDot aria-hidden="true" className="mx-auto h-6 w-auto sm:h-7" />
                    <span className="sr-only">Writ</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {ROWS.map(({ key, marks }) => (
                  <tr key={key}>
                    <th scope="row" className="border-t border-ink/10 py-4 pr-3 pl-2 text-left text-[14px] leading-[18px] font-normal sm:py-5 sm:pl-4 sm:text-[17px] sm:leading-[22px]">
                      {t(`rows.${key}`)}
                    </th>
                    {marks.map((mark, i) => (
                      <td key={i} className={`py-4 text-center sm:py-5 ${i < 2 ? "border-t border-ink/10" : ""}`}>
                        <MarkIcon mark={mark} strong={i === 2} />
                        <span className="sr-only">{t(`marks.${mark}`)}</span>
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
        <p className="mx-auto mt-4 max-w-[1040px] text-center text-[13px] text-ink/50">{t("note")}</p>
      </Container>
    </section>
  );
}

const head = "px-1 pt-5 pb-6 align-bottom text-[13px] leading-4 font-medium sm:pt-7 sm:pb-8 sm:text-[17px] sm:leading-[21px]";

function MarkIcon({ mark, strong }: { mark: Mark; strong: boolean }) {
  const color = strong ? "text-white" : mark === "yes" ? "text-ink/80" : "text-ink/35";
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 20 20"
      className={`mx-auto size-[18px] sm:size-5 ${color}`}
      fill="none"
      stroke="currentColor"
      strokeWidth={strong ? 2 : 1.6}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {mark === "yes" ? <path d="M4.5 10.5l3.5 3.5 7.5-8" /> : mark === "no" ? <path d="M5.5 5.5l9 9M14.5 5.5l-9 9" /> : <path d="M5 10h10" />}
    </svg>
  );
}
