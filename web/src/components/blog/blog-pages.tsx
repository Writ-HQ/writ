import { useFormatter, useLocale, useTranslations } from "next-intl";

import { ART } from "@/components/docs/iso-art";
import { DocText } from "@/components/docs/doc-text";
import { prose } from "@/components/help/help-layout";
import { Container } from "@/components/landing/container";
import { DashboardPreview } from "@/components/landing/dashboard-preview";
import { Closing } from "@/components/landing/sections";
import { BlogTopics } from "@/components/blog/blog-topics";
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

// Inside a bordered card: the drawing on its grid, edge to edge.
const ART_BOX = `flex items-center justify-center overflow-hidden bg-accent-soft/50 ${GRID}`;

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

/** A post in a list: a bordered card with its drawing, then what it is about. */
function PostCard({ post }: { post: Post }) {
  const locale = useLocale() as Locale;
  const Art = ART[post.art];
  return (
    <Link
      href={`/blog/${post.slug}`}
      className="group flex h-full flex-col overflow-hidden rounded-[16px] bg-white ring-1 ring-ink/[0.08] transition-shadow duration-300 hover:shadow-[0_12px_32px_-16px_rgb(0_0_0/0.18)] hover:ring-ink/[0.14]"
    >
      <div className={`aspect-[16/10] border-b border-ink/[0.06] ${ART_BOX}`}>
        <Art />
      </div>
      <div className="flex flex-1 flex-col p-6">
        <Meta post={post} />
        <h3 className="mt-3 text-[20px] leading-[1.25] font-medium tracking-[-0.025em] text-balance transition-colors group-hover:text-accent">{post[locale].title}</h3>
        <p className="mt-2 text-[15px] leading-[1.55] text-ink/60">{post[locale].description}</p>
      </div>
    </Link>
  );
}

/** Who wrote it: the Writ team, at the foot of the featured post. */
function Byline() {
  const t = useTranslations("Blog");
  return (
    <p className="flex items-center gap-3 text-[15px] leading-5">
      <span aria-hidden="true" className="flex size-10 shrink-0 items-center justify-center rounded-full bg-ink text-white">
        <WritMark className="h-3 w-auto" />
      </span>
      <span>
        <span className="block font-medium">{t("team")}</span>
        <span className="block text-ink/55">{t("teamRole")}</span>
      </span>
    </p>
  );
}

/**
 * The blog's first page: the newest post as a wide card (what it is on
 * the left, Writ's dashboard on the sky on the right), then every post
 * under topic tabs.
 */
export function BlogHome() {
  const t = useTranslations("Blog");
  const tags = useTranslations("Changelog.tags");
  const locale = useLocale() as Locale;
  const format = useFormatter();
  const first = posts[0];
  const topics = [...new Set(posts.map((p) => p.topic))];
  return (
    <main>
      <Container className="pt-10 pb-20 lg:pt-14 lg:pb-28">
        <h1 className="sr-only">{t("heading")}</h1>

        {first && (
          <Link
            href={`/blog/${first.slug}`}
            className="group grid overflow-hidden rounded-[20px] bg-white ring-1 ring-ink/[0.08] transition-shadow duration-300 hover:shadow-[0_16px_40px_-20px_rgb(0_0_0/0.2)] lg:min-h-[440px] lg:grid-cols-[minmax(300px,1fr)_2fr]"
          >
            <div className="order-2 flex flex-col justify-between gap-10 p-7 lg:order-1 lg:p-9">
              <div>
                <p className="text-[15px] leading-6 text-ink/60">
                  <time dateTime={first.date}>
                    {format.dateTime(new Date(`${first.date}T12:00:00Z`), { day: "numeric", month: "long", year: "numeric", timeZone: "UTC" })}
                  </time>
                  <span aria-hidden="true"> · </span>
                  {t("readTime", { minutes: readingMinutes(first[locale].body) })}
                </p>
                <h2 className="mt-4 text-[clamp(24px,2.4vw,30px)] leading-[1.2] font-medium tracking-[-0.03em] text-balance transition-colors group-hover:text-accent">
                  {first[locale].title}
                </h2>
                <p className="mt-3 text-[16px] leading-[1.6] text-ink/60">{first[locale].description}</p>
              </div>
              <Byline />
            </div>
            {/* Writ's dashboard (the public preview's fictional data) on the
                sky, set in from the top left and running off the other
                edges, as if on a larger screen. A picture only. */}
            <div aria-hidden="true" className="bg-sky relative order-1 h-[260px] overflow-hidden border-b border-ink/[0.06] sm:h-[360px] lg:order-2 lg:h-auto lg:border-b-0 lg:border-l">
              <div className="absolute top-8 left-6 origin-top-left scale-[0.5] transition-transform duration-500 ease-out group-hover:-translate-y-1 motion-reduce:transition-none sm:top-12 sm:left-10 sm:scale-[0.7] lg:top-14 lg:left-12 lg:scale-[0.82] xl:scale-[0.9]">
                <DashboardPreview />
              </div>
            </div>
          </Link>
        )}

        <BlogTopics
          label={t("topics")}
          tabs={[{ key: "all", label: t("allPosts") }, ...topics.map((k) => ({ key: k, label: tags(k) }))]}
          items={posts.map((post) => ({ key: post.slug, topic: post.topic, card: <PostCard post={post} /> }))}
        />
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
