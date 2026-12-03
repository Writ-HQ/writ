import { useTranslations } from "next-intl";

import { Link } from "@/i18n/navigation";
import type { SocialAccount } from "@/lib/inbox/inbox";

/**
 * Says which accounts Meta no longer lets Writ use, above the inbox and the
 * posts and beside a conversation's reply box: replies and posts through
 * them fail until they are connected again. Owners and admins get a link
 * to do it; others are told to ask.
 */
export function ReconnectNotice({
  accounts,
  canManage,
  className = "mt-4",
}: {
  accounts: Pick<SocialAccount, "id" | "name">[];
  canManage: boolean;
  /** Its spacing where it is placed: above a page's content by default. */
  className?: string;
}) {
  const t = useTranslations("App.inbox.reconnect");
  if (accounts.length === 0) return null;
  return (
    <div
      role="status"
      className={`${className} max-w-2xl rounded-xl bg-warning/10 px-4 py-3 text-[13.5px] leading-[1.55] text-warning`}
    >
      <p className="font-medium">
        {t("title", {
          count: accounts.length,
          names: accounts.map((a) => a.name).join(", "),
        })}
      </p>
      <p className="mt-1">{t("body", { count: accounts.length })}</p>
      {canManage ? (
        <p className="mt-1.5">
          <Link
            href="/app/inbox/accounts"
            className="font-medium underline underline-offset-2"
          >
            {t("action", { count: accounts.length })}
          </Link>
        </p>
      ) : (
        <p className="mt-1.5">{t("ask", { count: accounts.length })}</p>
      )}
    </div>
  );
}
