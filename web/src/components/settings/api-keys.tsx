"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useFormatter, useLocale, useTranslations } from "next-intl";
import { useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";

import { Button } from "@/components/app/button";
import { columnsFor, DataTable } from "@/components/app/data-table";
import { ConfirmButton, Dialog } from "@/components/app/dialog";
import { Field, Input, Select } from "@/components/app/field";
import { EmptyState } from "@/components/app/states";
import type { ActionResult } from "@/lib/actions/result";
import { useAction } from "@/lib/actions/use-action";
import { lifetimes, MAX_KEY_NAME, type ApiKey, type ApiKeyRole } from "@/lib/workspace/api-keys";

type Create = (locale: string, values: { name: string; role: string; days: number }) => Promise<ActionResult<{ token: string; prefix: string }>>;
type Revoke = (locale: string, keyId: string) => Promise<ActionResult>;

const schema = z.object({ name: z.string().trim().min(1).max(MAX_KEY_NAME), role: z.string(), days: z.string() });
type Values = z.infer<typeof schema>;

/** Makes a key, then shows its secret once, to copy. */
export function CreateApiKeyButton({ roles, create }: { roles: ApiKeyRole[]; create: Create }) {
  const t = useTranslations("App.apiKeys");
  const [open, setOpen] = useState(false);
  const [token, setToken] = useState<string | null>(null);
  const close = (o: boolean) => {
    setOpen(o);
    if (!o) setToken(null);
  };
  return (
    <>
      <Button variant="primary" onClick={() => setOpen(true)}>
        {t("create")}
      </Button>
      <Dialog open={open} onOpenChange={close} title={token ? t("madeTitle") : t("createTitle")} description={token ? t("madeBody") : t("createBody")}>
        {token ? <Secret token={token} onDone={() => close(false)} /> : <CreateForm roles={roles} create={create} onMade={setToken} />}
      </Dialog>
    </>
  );
}

function CreateForm({ roles, create, onMade }: { roles: ApiKeyRole[]; create: Create; onMade: (token: string) => void }) {
  const t = useTranslations("App.apiKeys");
  const tr = useTranslations("App.roles");
  const locale = useLocale();
  const { run, pending } = useAction(create);
  const form = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: { name: "", role: roles.includes("staff") ? "staff" : roles[0], days: "90" },
  });
  const submit = form.handleSubmit(async (values) => {
    const result = await run([locale, { name: values.name, role: values.role, days: Number(values.days) }], undefined, { too_many_api_keys: t("tooMany") });
    if (result.ok) onMade(result.data.token);
    else if (result.fields?.name) form.setError("name", { message: t("nameInvalid") });
  });
  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-4">
      <Field label={t("name")} hint={t("nameHint")} error={form.formState.errors.name ? t("nameInvalid") : undefined}>
        {(ids) => <Input autoComplete="off" maxLength={MAX_KEY_NAME} {...ids} {...form.register("name")} />}
      </Field>
      <Field label={t("role")} hint={t("roleHint")}>
        {(ids) => (
          <Select {...ids} {...form.register("role")}>
            {roles.map((r) => (
              <option key={r} value={r}>
                {tr(r)}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field label={t("expires")}>
        {(ids) => (
          <Select {...ids} {...form.register("days")}>
            {lifetimes.map((d) => (
              <option key={d} value={String(d)}>
                {d === 0 ? t("never") : t("days", { count: d })}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <div className="mt-2 flex justify-end">
        <Button type="submit" variant="primary" pending={pending}>
          {t("createSubmit")}
        </Button>
      </div>
    </form>
  );
}

function Secret({ token, onDone }: { token: string; onDone: () => void }) {
  const t = useTranslations("App.apiKeys");
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(token);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };
  return (
    <div className="flex flex-col gap-4">
      <Input readOnly value={token} aria-label={t("secretLabel")} onFocus={(e) => e.currentTarget.select()} className="font-mono text-[12.5px]" />
      <p className="text-[12.5px] text-muted">{t("secretOnce")}</p>
      <div className="flex justify-end gap-2">
        <Button onClick={copy}>{copied ? t("copied") : t("copy")}</Button>
        <Button variant="primary" onClick={onDone}>
          {t("done")}
        </Button>
      </div>
    </div>
  );
}

/** The workspace's keys, newest first, with what each has done lately. */
export function ApiKeyList({ keys, timeZone, revoke }: { keys: ApiKey[]; timeZone: string; revoke: Revoke }) {
  const t = useTranslations("App.apiKeys");
  const tr = useTranslations("App.roles");
  const format = useFormatter();
  const locale = useLocale();
  const { run } = useAction(revoke);
  const columns = useMemo(() => {
    const col = columnsFor<ApiKey>();
    const when = (iso: string | null | undefined) => (iso ? format.dateTime(new Date(iso), { dateStyle: "medium", timeZone }) : "—");
    return [
      col.accessor("name", {
        header: t("name"),
        cell: (c) => (
          <span>
            <span className="font-medium">{c.getValue()}</span>
            <code className="ml-2 text-[12px] text-muted">{c.row.original.prefix}…</code>
          </span>
        ),
      }),
      col.accessor("role", { header: t("role"), cell: (c) => tr(c.getValue()) }),
      col.display({ id: "made", header: t("made"), cell: (c) => `${when(c.row.original.created_at)} · ${c.row.original.created_by?.display_name || t("formerMember")}` }),
      col.accessor("last_used_at", { header: t("lastUsed"), cell: (c) => when(c.getValue()) }),
      col.accessor("requests_last_30_days", { header: t("requests"), cell: (c) => format.number(c.getValue()) }),
      col.accessor("status", {
        header: t("status"),
        cell: (c) => (
          <span title={c.getValue() === "expired" || c.getValue() === "active" ? when(c.row.original.expires_at) : undefined}>{t(`statuses.${c.getValue()}`)}</span>
        ),
      }),
      col.display({
        id: "revoke",
        header: () => <span className="sr-only">{t("revoke")}</span>,
        cell: (c) =>
          c.row.original.status === "revoked" ? null : (
            <ConfirmButton
              title={t("revokeTitle", { name: c.row.original.name })}
              description={t("revokeBody")}
              confirmLabel={t("revoke")}
              danger
              variant="danger-ghost"
              onConfirm={async () => (await run([locale, c.row.original.id], t("revoked"))).ok}
            >
              {t("revoke")}
            </ConfirmButton>
          ),
      }),
    ];
  }, [t, tr, format, timeZone, run, locale]);
  return <DataTable columns={columns} data={keys} label={t("title")} empty={<EmptyState title={t("none")} body={t("noneBody")} />} />;
}
