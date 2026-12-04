import type { Metadata } from "next";
import { hasLocale } from "next-intl";
import { getTranslations } from "next-intl/server";
import { notFound, redirect } from "next/navigation";

import { LoadError, NoAccess } from "@/components/app/states";
import { Card, PageTitle } from "@/components/dashboard/kit";
import { PostForm } from "@/components/posts/post-form";
import { Link } from "@/i18n/navigation";
import { routing } from "@/i18n/routing";
import { callApi } from "@/lib/api/call";
import { orProblem } from "@/lib/people/server";
import { canEdit, postToForm } from "@/lib/posts/posts";
import { loadAccounts } from "@/lib/posts/server";
import { can } from "@/lib/workspace/roles";
import { requireWorkspace } from "@/lib/workspace/server";
import { isId } from "@/lib/workspace/workspace";

import { updatePost, uploadPicture } from "../../actions";

type Props = { params: Promise<{ locale: string; id: string }> };

export async function generateMetadata(): Promise<Metadata> {
  const t = await getTranslations("App.postForm");
  return { title: `${t("editTitle")} — Writ` };
}

// Changing a post. Any change sends it back to draft, so what is published
// is always exactly what was approved (decision 0025).
export default async function EditPostPage({ params }: Props) {
  const { locale, id } = await params;
  if (!hasLocale(routing.locales, locale) || !isId(id)) notFound();
  const ws = await requireWorkspace(locale);
  const ctx = { ...ws, locale };
  const t = await getTranslations("App.postForm");
  if (!can(ws.current.role, "post.write")) {
    const tx = await getTranslations("App.noAccess");
    return <NoAccess title={tx("title")} body={tx("body")} />;
  }
  const [got, accounts] = await Promise.all([
    callApi(() => ws.api.GET("/v1/tenants/{tenant_id}/social-posts/{post_id}", { params: { path: { tenant_id: ws.current.id, post_id: id } } })),
    loadAccounts(ctx),
  ]);
  if (!got.ok && got.status === 404) notFound();
  const post = orProblem(got, ctx);
  if (!post) throw new Error("post: could not be loaded");
  // Published, or being published: there is nothing left to change.
  if (!canEdit(post)) redirect(`/${locale}/app/posts/${id}`);

  return (
    <div>
      <Link href={`/app/posts/${id}`} className="text-[13px] text-muted hover:text-ink">
        ← {t("backToPost")}
      </Link>
      <div className="mt-3">
        <PageTitle title={t("editTitle")} />
      </div>
      <div className="mt-6 max-w-3xl">
        {accounts === null ? (
          <LoadError title={t("accountsError")} body={t("accountsErrorBody")} />
        ) : (
          <Card>
            <PostForm postId={id} initial={postToForm(post, ws.current.timeZone)} accounts={accounts} wasApproved={post.status !== "draft"} update={updatePost} upload={uploadPicture} />
          </Card>
        )}
      </div>
    </div>
  );
}
