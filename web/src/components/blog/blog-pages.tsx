import { useFormatter, useLocale, useTranslations } from "next-intl";

import { ART } from "@/components/docs/iso-art";
import { DocText } from "@/components/docs/doc-text";
import { prose } from "@/components/help/help-layout";
import { Container } from "@/components/landing/container";
import { Closing } from "@/components/landing/sections";
import { ArrowRight } from "@/components/ui/icons";
import { WritMark } from "@/components/ui/logo";
import { posts, readingMinutes, type Post } from "@/content/blog/posts";
import { parseDoc } from "@/content/docs/markdown";
import { Link } from "@/i18n/navigation";
import type { Locale } from "@/i18n/routing";

// The blog (/blog and /blog/<slug>): posts from the Writ team, in the
// documentation's Markdown, each with one of its line drawings. The
// posts are in src/content/blog/posts.ts.

// The faint grid behind the drawings, as in the documentation.
const GRID =
  "[background-image:linear-gradient(rgb(44_106_143/0.09)_1px,transparent_1px),linear-gradient(90deg,rgb(44_106_143/0.09)_1px,transparent_1px)] [background-size:28px_28px] [background-position:center]";

const PANEL = `flex items-center justify-center overflow-hidden rounded-[20px] bg-accent-soft/50 ring-1 ring-accent/[0.12] ring-inset transition-shadow duration-300 group-hover:ring-accent/30 ${GRID}`;

/** A post's topic, date and reading time, on one line. */
function Meta({ post }: { post: Post }) {
  const t = useTranslations("Blog");
  const tags = useTranslations("Changelog.tags");
  const locale = useLocale() as Locale;
  const format = useFormatter();
  const date = format.dateTime(new Date(`${post.date}T12:00:00Z`), { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" });
  return (
    <p className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[13.5px] leading-5 text-ink/55">
      <span className="rounded-full bg-accent-soft px-2.5 py-0.5 text-xs leading-[18px] font-medium text-accent">{tags(post.topic)}</span>
      <time dateTime={post.date}>{date}</time>
      <span aria-hidden="true">·</span>
      <span>{t("readTime", { minutes: readingMinutes(post[locale].body) })}</span>
    </p>
  );
}

/** A post in a list: its drawing, then what it is about. */
function PostCard({ post }: { post: Post }) {
  const locale = useLocale() as Locale;
  const Art = ART[post.art];
  return (
    <Link href={`/blog/${post.slug}`} className="group block rounded-[20px]">
      <div className={`aspect-[16/10] ${PANEL}`}>
        <Art />
      </div>
      <div className="mt-5">
        <Meta post={post} />
        <h3 className="mt-2.5 text-[21px] leading-[1.25] font-medium tracking-[-0.025em] text-balance transition-colors group-hover:text-accent">{post[locale].title}</h3>
        <p className="mt-2 text-[15px] leading-[1.55] text-ink/60">{post[locale].description}</p>
      </div>
    </Link>
  );
}

/** The blog's first page: the newest post large, then the others. */
export function BlogHome() {
  const t = useTranslations("Blog");
  const locale = useLocale() as Locale;
  const [first, ...rest] = posts;
  const FirstArt = first ? ART[first.art] : null;
  return (
    <main>
      <Container className="pt-10 pb-20 lg:pt-16 lg:pb-28">
        <header className="max-w-[760px]">
          <p className="text-sm leading-[21px] font-medium text-accent">{t("title")}</p>
          <h1 className="mt-3 text-[clamp(38px,5vw,64px)] leading-[1.02] font-normal tracking-[-0.04em] text-balance">{t("heading")}</h1>
          <p className="mt-5 max-w-[600px] text-lg leading-[1.55] tracking-[-0.015em] text-pretty text-ink/60">{t("subtitle")}</p>
        </header>

        {first && FirstArt && (
          <Link href={`/blog/${first.slug}`} className="group mt-12 grid items-center gap-8 rounded-[20px] lg:mt-16 lg:grid-cols-[1.25fr_1fr] lg:gap-14">
            <div className={`aspect-[16/10] ${PANEL}`}>
              <FirstArt />
            </div>
            <div>
              <p className="text-[13.5px] leading-5 font-medium text-ink">{t("latest")}</p>
              <div className="mt-3">
                <Meta post={first} />
              </div>
              <h2 className="mt-3 text-[clamp(28px,3vw,40px)] leading-[1.1] font-normal tracking-[-0.035em] text-balance transition-colors group-hover:text-accent">
                {first[locale].title}
              </h2>
              <p className="mt-4 text-[17px] leading-[1.6] text-ink/60">{first[locale].description}</p>
              <p className="mt-6 inline-flex items-center gap-1.5 text-[15px] font-medium text-accent">
                {t("readPost")}
                <ArrowRight className="size-4 transition-transform group-hover:translate-x-0.5 motion-reduce:transition-none" />
              </p>
            </div>
          </Link>
        )}

        {rest.length > 0 && (
          <ul className="mt-16 grid gap-x-6 gap-y-12 border-t border-ink/[0.07] pt-12 sm:grid-cols-2 lg:grid-cols-3">
            {rest.map((post) => (
              <li key={post.slug}>
                <PostCard post={post} />
              </li>
            ))}
          </ul>
        )}
      </Container>
      <Closing />
    </main>
  );
}

/** One post, and the others under it. */
export function BlogPost({ post }: { post: Post }) {
  const t = useTranslations("Blog");
  const locale = useLocale() as Locale;
  const text = post[locale];
  const { intro, sections } = parseDoc(text.body);
  const Art = ART[post.art];
  const others = posts.filter((p) => p.slug !== post.slug).slice(0, 3);
  return (
    <main>
      <Container className="pt-8 pb-20 lg:pt-12 lg:pb-28">
        <article className="mx-auto max-w-[720px]">
          <Link href="/blog" className="inline-flex items-center gap-1.5 text-sm font-medium text-ink/60 transition-colors hover:text-ink">
            <ArrowRight className="size-4 -scale-x-100" />
            {t("allPosts")}
          </Link>
          <div className="mt-8">
            <Meta post={post} />
          </div>
          <h1 className="mt-4 text-[clamp(34px,4.4vw,52px)] leading-[1.06] font-normal tracking-[-0.04em] text-balance">{text.title}</h1>
          <p className="mt-4 text-xl leading-[1.5] tracking-[-0.015em] text-pretty text-ink/60">{text.description}</p>
          <p className="mt-6 flex items-center gap-2.5 text-[14.5px] font-medium">
            <span aria-hidden="true" className="flex size-8 items-center justify-center rounded-full bg-ink text-white">
              <WritMark className="h-2.5 w-auto" />
            </span>
            {t("byline")}
          </p>
          <div aria-hidden="true" className={`mt-10 aspect-[16/9] ${PANEL}`}>
            <Art />
          </div>
          <div className={`mt-10 space-y-5 ${prose}`}>
            {intro.map((b, i) => (
              <DocText key={i} block={b} />
            ))}
          </div>
          {sections.map((s) => (
            <section key={s.id} id={s.id} className="mt-12 scroll-mt-20">
              <h2 className="text-[26px] leading-[1.2] font-medium tracking-[-0.03em] text-balance">{s.title}</h2>
              <div className={`mt-4 space-y-5 ${prose}`}>
                {s.blocks.map((b, i) => (
                  <DocText key={i} block={b} />
                ))}
              </div>
            </section>
          ))}
        </article>

        {others.length > 0 && (
          <section aria-labelledby="more-posts" className="mx-auto mt-20 max-w-[1120px] border-t border-ink/[0.07] pt-12">
            <h2 id="more-posts" className="text-[26px] leading-[1.2] font-medium tracking-[-0.03em]">
              {t("more")}
            </h2>
            <ul className="mt-8 grid gap-x-6 gap-y-12 sm:grid-cols-2 lg:grid-cols-3">
              {others.map((p) => (
                <li key={p.slug}>
                  <PostCard post={p} />
                </li>
              ))}
            </ul>
          </section>
        )}
      </Container>
      <Closing />
    </main>
  );
}
