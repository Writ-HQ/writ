import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound } from "next/navigation";

import { buttonStyles } from "@/components/app/button";
import { EmptyState, LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { PostForm } from "@/components/posts/post-form";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { emptyPost, postableAccounts } from "@/lib/posts/posts";
import { loadAccounts } from "@/lib/posts/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";

import { createPost, uploadPicture } from "../actions";

type Props = { params: Promise<{ locale: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.postForm");
  return { title: `${t("newTitle")} — Writ` };
}

// Writing a post: a draft, published only once an owner or admin approves it.
export default async function NewPostPage({ params }: Props) {
  const { locale } = await params;
  if (!hasLocale(routing.locales, locale)) notFound();
  const ws = await requireWorkspace(locale);
  const t = await getTranslations("App.postForm");
  const tp = await getTranslations("App.posts");
  if (!can(ws.current.role, "post.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const accounts = await loadAccounts({ ...ws, locale });
  const pages = postableAccounts(accounts ?? []);

  return (
    <div>
      <Link href="/app/posts" className="text-[13px] text-muted hover:text-ink">
        ← {t("back")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("newTitle")} description={t("newDescription")} />
      </div>
      <div className="mt-6 max-w-3xl">
        {accounts === null ? (
          <LoadError title={tp("loadError")} body={tp("loadErrorBody")} />
        ) : pages.length === 0 ? (
          <EmptyState
            title={tp("noPageTitle")}
            body={can(ws.current.role, "social.manage") ? tp("noPageBodyManager") : tp("noPageBody")}
            action={
              <Link href="/app/inbox" className={buttonStyles({ variant: "primary" })}>
                {tp("goToInbox")}
              </Link>
            }
          />
        ) : (
          <Card>
            <PostForm postId={null} initial={emptyPost(pages.length === 1 ? pages[0]!.id : "")} accounts={accounts} create={createPost} upload={uploadPicture} />
          </Card>
        )}
      </div>
    </div>
  );
}
