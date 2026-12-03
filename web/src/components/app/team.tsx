"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";

import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { can, type Role } from "@/lib/workspace/roles";
import { assignableRoles, canManageMember, invitableRoles, inviteLink } from "@/lib/workspace/team";

import { Button } from "./button";
import { columnsFor, DataTable } from "./data-table";
import { ConfirmButton, Dialog } from "./dialog";
import { Field, Input, Select } from "./field";

export type TeamMember = { id: string; user_id: string; display_name: string; email: string | null; role: Role; created_at: string };
export type TeamInvitation = { id: string; email: string; role: Role; expires_at: string };

type Actions = {
  changeRole: (locale: string, memberId: string, role: string) => Promise<ActionResult>;
  removeMember: (locale: string, memberId: string) => Promise<ActionResult>;
  leaveWorkspace: (locale: string, memberId: string) => Promise<ActionResult>;
  invite: (locale: string, values: { email: string; role: string }) => Promise<ActionResult<{ token: string }>>;
  revokeInvitation: (locale: string, invitationId: string) => Promise<ActionResult>;
};

/**
 * The workspace's team. What it offers follows the user's role; the API
 * checks every change again (decision 0009).
 */
export function Team({
  headingId,
  workspaceName,
  role,
  myUserId,
  members,
  invitations,
  actions,
}: {
  headingId: string;
  workspaceName: string;
  role: Role;
  myUserId: string;
  /** Null when the role may not see the team. */
  members: TeamMember[] | null;
  /** Null when the role may not manage invitations. */
  invitations: TeamInvitation[] | null;
  actions: Actions;
}) {
  const t = useTranslations("App.team");
  const tr = useTranslations("App.roles");
  const manage = can(role, "member.manage");
  return (
    <div className="flex flex-col gap-8">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 id={headingId} className="text-[17px] font-semibold tracking-[-0.01em]">
            {t("title")}
          </h2>
          <p className="mt-0.5 text-[13.5px] text-muted">{t("yourRole", { workspace: workspaceName, role: tr(role) })}</p>
        </div>
        {manage && <InviteButton role={role} invite={actions.invite} />}
      </div>

      {members ? (
        <Members members={members} role={role} myUserId={myUserId} actions={actions} />
      ) : (
        <p className="rounded-[20px] bg-white px-5 py-4 text-[13.5px] text-muted ring-1 ring-line">{t("volunteerNote")}</p>
      )}

      {invitations && <Invitations invitations={invitations} revoke={actions.revokeInvitation} />}
    </div>
  );
}

const memberColumns = columnsFor<TeamMember>();

function Members({ members, role, myUserId, actions }: { members: TeamMember[]; role: Role; myUserId: string; actions: Actions }) {
  const t = useTranslations("App.team");
  const format = useFormatter();
  const columns = useMemo(
    () =>
      memberColumns.columns([
        memberColumns.display({
          id: "person",
          header: () => t("columns.person"),
          cell: ({ row }) => {
            const m = row.original;
            return (
              <span className="flex flex-col">
                <span className="font-medium">
                  {m.display_name || m.email || t("unnamed")}
                  {m.user_id === myUserId && <span className="ml-1.5 text-[12px] font-normal text-muted">{t("you")}</span>}
                </span>
                {m.display_name && m.email && <span className="text-[12.5px] text-muted">{m.email}</span>}
              </span>
            );
          },
        }),
        memberColumns.display({
          id: "role",
          header: () => t("columns.role"),
          cell: ({ row }) => <RoleCell member={row.original} actor={role} self={row.original.user_id === myUserId} changeRole={actions.changeRole} />,
        }),
        memberColumns.accessor("created_at", {
          header: () => t("columns.joined"),
          cell: ({ getValue }) => <span className="whitespace-nowrap text-muted">{format.dateTime(new Date(getValue()), { dateStyle: "medium" })}</span>,
        }),
        memberColumns.display({
          id: "actions",
          header: () => <span className="sr-only">{t("columns.actions")}</span>,
          cell: ({ row }) => <MemberActions member={row.original} actor={role} self={row.original.user_id === myUserId} actions={actions} />,
        }),
      ]),
    [t, format, role, myUserId, actions],
  );
  return <DataTable columns={columns} data={members} label={t("membersLabel")} />;
}

function RoleCell({ member, actor, self, changeRole }: { member: TeamMember; actor: Role; self: boolean; changeRole: Actions["changeRole"] }) {
  const t = useTranslations("App.team");
  const tr = useTranslations("App.roles");
  const locale = useLocale();
  const { run, pending } = useAction(changeRole);
  if (!canManageMember(actor, member.role, self)) return <span>{tr(member.role)}</span>;
  const name = member.display_name || member.email || t("unnamed");
  return (
    <Select
      aria-label={t("roleFor", { name })}
      value={member.role}
      disabled={pending}
      onChange={(e) => void run([locale, member.id, e.target.value], t("roleChanged", { name }))}
      className="h-8 w-auto min-w-[8.5rem] text-[13px]"
    >
      {assignableRoles(actor).map((r) => (
        <option key={r} value={r}>
          {tr(r)}
        </option>
      ))}
    </Select>
  );
}

function MemberActions({ member, actor, self, actions }: { member: TeamMember; actor: Role; self: boolean; actions: Actions }) {
  const t = useTranslations("App.team");
  const locale = useLocale();
  const remove = useAction(actions.removeMember);
  const leave = useAction(actions.leaveWorkspace);
  const name = member.display_name || member.email || t("unnamed");
  if (self) {
    return (
      <div className="flex justify-end">
        <ConfirmButton
          variant="ghost"
          title={t("leaveTitle")}
          description={t("leaveBody")}
          confirmLabel={t("leave")}
          danger
          onConfirm={async () => (await leave.run([locale, member.id])).ok}
        >
          {t("leave")}
        </ConfirmButton>
      </div>
    );
  }
  if (!canManageMember(actor, member.role, false)) return null;
  return (
    <div className="flex justify-end">
      <ConfirmButton
        variant="danger-ghost"
        title={t("removeTitle", { name })}
        description={t("removeBody")}
        confirmLabel={t("remove")}
        danger
        onConfirm={async () => (await remove.run([locale, member.id], t("removed", { name }))).ok}
      >
        {t("remove")}
      </ConfirmButton>
    </div>
  );
}

function Invitations({ invitations, revoke }: { invitations: TeamInvitation[]; revoke: Actions["revokeInvitation"] }) {
  const t = useTranslations("App.team");
  const tr = useTranslations("App.roles");
  const format = useFormatter();
  const locale = useLocale();
  const { run } = useAction(revoke);
  return (
    <div>
      <h3 className="text-[15px] font-semibold tracking-[-0.01em]">{t("pendingTitle")}</h3>
      {invitations.length === 0 ? (
        <p className="mt-2 text-[13.5px] text-muted">{t("pendingEmpty")}</p>
      ) : (
        <ul className="mt-3 divide-y divide-line rounded-[20px] bg-white ring-1 ring-line">
          {invitations.map((i) => (
            <li key={i.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-[13.5px]">
              <span className="min-w-0 flex-1 truncate font-medium">{i.email}</span>
              <span className="text-muted">{tr(i.role)}</span>
              <span className="text-muted">{t("expires", { date: format.dateTime(new Date(i.expires_at), { dateStyle: "medium" }) })}</span>
              <ConfirmButton
                variant="ghost"
                title={t("revokeTitle", { email: i.email })}
                description={t("revokeBody")}
                confirmLabel={t("revoke")}
                onConfirm={async () => (await run([locale, i.id], t("revoked"))).ok}
              >
                {t("revoke")}
              </ConfirmButton>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

const inviteSchema = z.object({ email: z.email().max(320), role: z.enum(["owner", "admin", "staff", "volunteer"]) });
type InviteValues = z.infer<typeof inviteSchema>;

/**
 * Inviting someone: the form, then the one-time link to send. Other
 * screens reuse it with a role chosen for them (the Volunteers page) and
 * their own label.
 */
export function InviteButton({ role, invite, defaultRole = "staff", label }: { role: Role; invite: Actions["invite"]; defaultRole?: Role; label?: string }) {
  const t = useTranslations("App.team");
  const [open, setOpen] = useState(false);
  const [link, setLink] = useState<string | null>(null);
  const close = (o: boolean) => {
    setOpen(o);
    if (!o) setLink(null);
  };
  return (
    <>
      <Button variant="primary" onClick={() => setOpen(true)}>
        {label ?? t("invite")}
      </Button>
      <Dialog open={open} onOpenChange={close} title={link ? t("linkTitle") : (label ?? t("inviteTitle"))} description={link ? t("linkBody") : t("inviteBody")}>
        {link ? <InviteLink link={link} onDone={() => close(false)} /> : <InviteForm role={role} defaultRole={defaultRole} invite={invite} onInvited={setLink} />}
      </Dialog>
    </>
  );
}

function InviteForm({ role, defaultRole, invite, onInvited }: { role: Role; defaultRole: Role; invite: Actions["invite"]; onInvited: (link: string) => void }) {
  const t = useTranslations("App.team");
  const tr = useTranslations("App.roles");
  const locale = useLocale();
  const { run, pending } = useAction(invite);
  const choices = invitableRoles(role);
  const form = useForm<InviteValues>({ resolver: zodResolver(inviteSchema), defaultValues: { email: "", role: choices.includes(defaultRole) ? defaultRole : "staff" } });
  const submit = form.handleSubmit(async (values) => {
    const result = await run([locale, values]);
    if (result.ok) onInvited(inviteLink(window.location.origin, locale, result.data.token));
    else if (result.fields?.email || result.error === "already_member") form.setError("email", { message: result.error === "already_member" ? t("alreadyMember") : t("emailInvalid") });
  });
  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label={t("email")} error={form.formState.errors.email ? (form.formState.errors.email.message ?? t("emailInvalid")) : undefined}>
        {(ids) => <Input type="email" autoComplete="off" {...ids} {...form.register("email")} />}
      </Field>
      <Field label={t("role")} hint={t("roleHint")}>
        {(ids) => (
          <Select {...ids} {...form.register("role")}>
            {choices.map((r) => (
              <option key={r} value={r}>
                {tr(r)}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <div className="mt-2 flex justify-end">
        <Button type="submit" variant="primary" pending={pending}>
          {t("createLink")}
        </Button>
      </div>
    </form>
  );
}

function InviteLink({ link, onDone }: { link: string; onDone: () => void }) {
  const t = useTranslations("App.team");
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(link);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };
  return (
    <div className="flex flex-col gap-4">
      <Input readOnly value={link} aria-label={t("linkLabel")} onFocus={(e) => e.currentTarget.select()} className="font-mono text-[12.5px]" />
      <p className="text-[12.5px] text-muted">{t("linkOnce")}</p>
      <div className="flex justify-end gap-2">
        <Button onClick={copy}>{copied ? t("copied") : t("copy")}</Button>
        <Button variant="primary" onClick={onDone}>
          {t("done")}
        </Button>
      </div>
    </div>
  );
}
