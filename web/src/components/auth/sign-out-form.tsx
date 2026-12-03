import type { ReactNode } from "react";

import { LOGOUT_ROUTE } from "@/lib/auth/paths";

type Props = {
  locale: string;
  className?: string;
  children: ReactNode;
  /** For a button inside a menu. */
  role?: "menuitem";
};

// Sign-out is a form post, not a link, so that another site cannot sign
// people out by linking to it (src/lib/auth/routes.ts checks the origin).
// It works without JavaScript.
export function SignOutForm({ locale, className, children, role }: Props) {
  return (
    <form method="post" action={LOGOUT_ROUTE}>
      <input type="hidden" name="locale" value={locale} />
      <button type="submit" role={role} className={className}>
        {children}
      </button>
    </form>
  );
}
