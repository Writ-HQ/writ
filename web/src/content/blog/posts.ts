import type { Tag } from "@/content/changelog/entries";
import type { Locale } from "@/i18n/routing";

// The blog's posts, newest first, for /blog. The body is written in the
// documentation's Markdown (src/content/docs/markdown.ts). Write as the
// Writ team, only about what is built, with no made-up customers, quotes
// or figures, and in both languages.

/** A post's drawing, from the documentation's line drawings. */
export type PostArt = "vault" | "envelope" | "steps";

type Text = { title: string; description: string; body: string };

export type Post = {
  slug: string;
  /** YYYY-MM-DD. */
  date: string;
  /** One of the changelog's tags, named the same way. */
  topic: Tag;
  art: PostArt;
} & Record<Locale, Text>;

export const posts: Post[] = [
  {
    slug: "data-in-canada",
    date: "2026-12-14",
    topic: "privacy",
    art: "vault",
    en: {
      title: "Why Writ keeps your data in Canada",
      description: "Where your contacts’ details live, what never leaves, and what no software can promise.",
      body: `
An office helping someone with a pension, a charity’s list of donors, a group’s volunteers: the people in them trust you with their details. Writ is built to keep those details in Canada, and to keep them yours.
## Where it lives
Writ runs in Amazon Web Services’ Canada (Central) region, in Montréal. Your contacts, the files you upload, the exports you make and the email Writ sends all start and stay there.
## What never leaves
- **Addresses.** To put a household on the map or in its riding, Writ works it out itself, from open Canadian data it keeps. No address is sent to a mapping company.
- **Your workspace.** Each organisation’s data is separated from every other’s in the database itself, not only in the app. And Writ refuses to move people from an office’s workspace into a campaign’s.
- **Error reports.** When something breaks, Writ records what broke, not who it happened to: no names, no email addresses, no message text.
## What no software can promise
Some things leave by their nature. A message someone sends your Facebook Page comes through Meta, and your reply goes back the same way. An email you send goes wherever the person keeps their inbox. The companies Writ relies on are listed on its [subprocessors page](/subprocessors).
## What you can do with it
1. **See what you hold** An access report gathers everything Writ has about one person on one page.
2. **Erase it** When someone asks, they can be erased for good, and a later import can’t bring them back.
3. **Know who did what** Owners see every change in the activity log, which nobody can edit.
> **Not legal advice** How privacy law applies to you depends on your organisation. Writ is built to help you keep your promises, not to make them for you.
Read more in [Privacy and your data](/docs/privacy-data), or see [how Writ is secured](/security).
`,
    },
    fr: {
      title: "Pourquoi Writ garde vos données au Canada",
      description: "Où vivent les coordonnées de vos contacts, ce qui ne sort jamais, et ce qu’aucun logiciel ne peut promettre.",
      body: `
Un bureau qui aide quelqu’un avec sa pension, la liste des donateurs d’un organisme, les bénévoles d’un groupe : les personnes qui s’y trouvent vous confient leurs coordonnées. Writ est conçu pour les garder au Canada, et pour qu’elles restent les vôtres.
## Où elles se trouvent
Writ fonctionne dans la région Canada (Centre) d’Amazon Web Services, à Montréal. Vos contacts, les fichiers que vous téléversez, les exportations que vous faites et les courriels que Writ envoie partent tous de là et y restent.
## Ce qui ne sort jamais
- **Les adresses.** Pour placer un ménage sur la carte ou dans sa circonscription, Writ fait le calcul lui-même, à partir de données ouvertes canadiennes qu’il conserve. Aucune adresse n’est envoyée à une entreprise de cartographie.
- **Votre espace de travail.** Les données de chaque organisation sont séparées de celles des autres dans la base de données même, pas seulement dans l’application. Et Writ refuse de déplacer des personnes de l’espace d’un bureau vers celui d’une campagne.
- **Les rapports d’erreurs.** Quand quelque chose se brise, Writ note ce qui s’est brisé, pas à qui c’est arrivé : aucun nom, aucune adresse courriel, aucun texte de message.
## Ce qu’aucun logiciel ne peut promettre
Certaines choses sortent par nature. Un message envoyé à votre page Facebook passe par Meta, et votre réponse repart par le même chemin. Un courriel que vous envoyez va là où la personne garde sa boîte de réception. Les entreprises sur lesquelles Writ s’appuie sont nommées sur sa [page des sous-traitants](/subprocessors).
## Ce que vous pouvez en faire
1. **Voir ce que vous détenez** Un rapport d’accès rassemble sur une page tout ce que Writ a sur une personne.
2. **L’effacer** Quand quelqu’un le demande, il peut être effacé pour de bon, et une importation plus tard ne peut pas le ramener.
3. **Savoir qui a fait quoi** Les propriétaires voient chaque changement dans le journal d’activité, que personne ne peut modifier.
> **Ce n’est pas un avis juridique** La façon dont les lois sur la vie privée s’appliquent à vous dépend de votre organisation. Writ est conçu pour vous aider à tenir vos promesses, pas pour les faire à votre place.
Pour en savoir plus, lisez [Confidentialité et vos données](/docs/privacy-data), ou voyez [comment Writ est protégé](/security).
`,
    },
  },
  {
    slug: "double-opt-in",
    date: "2026-12-14",
    topic: "email",
    art: "envelope",
    en: {
      title: "Double opt-in, explained",
      description: "Why someone who signs up confirms by email before Writ adds them, and why that is worth the extra step.",
      body: `
When someone fills in one of your signup forms, Writ doesn’t add them straight away. It sends them an email with a link, and waits. Only when they select the link do they join your contacts. That second step is called double opt-in.
## Why wait?
- **Typos.** An address typed wrong never reaches the person, so it never lands on your list.
- **Someone else’s address.** Nobody can sign up a neighbour or a stranger. The person who owns the inbox has to say yes.
- **A record you can show.** Writ keeps when and how each person agreed. For the messages it covers, Canada’s anti-spam law puts it on the sender to show consent.
- **Email that arrives.** A list of people who asked to hear from you tends to bounce less and be marked as spam less often.
## What happens when they confirm
1. **They are added** Or, if they are already in your contacts, Writ finds them and leaves their details as they are.
2. **Consent is recorded** In their consent history, with the form it came from.
3. **Tags are added** The ones you chose for the form, so you can find everyone who signed up.
4. **A welcome, if you want one** Turn on the automatic welcome in Email, and it goes out soon after they confirm.
## The same care everywhere
Events, volunteer shifts and petitions ask people to confirm by email too. Answering or signing doesn’t sign anyone up for your emails: only those who tick the box to keep hearing from you are.
## And when they want out
Every email has an unsubscribe link that works in one click. It withdraws their consent to email at once, and Writ won’t write to them again unless they sign up again.
See [Signup forms](/docs/signup-forms) and [Consent](/docs/consent) to set one up.
`,
    },
    fr: {
      title: "La double confirmation, expliquée",
      description: "Pourquoi une personne qui s’inscrit confirme par courriel avant que Writ l’ajoute, et pourquoi cette étape en vaut la peine.",
      body: `
Quand quelqu’un remplit l’un de vos formulaires d’inscription, Writ ne l’ajoute pas tout de suite. Il lui envoie un courriel avec un lien, et attend. C’est seulement quand la personne sélectionne le lien qu’elle rejoint vos contacts. Cette deuxième étape s’appelle la double confirmation.
## Pourquoi attendre?
- **Les fautes de frappe.** Une adresse mal tapée n’atteint jamais la personne, alors elle n’arrive jamais dans votre liste.
- **L’adresse de quelqu’un d’autre.** Personne ne peut inscrire un voisin ou un inconnu. La personne à qui appartient la boîte de réception doit dire oui.
- **Une preuve à montrer.** Writ garde quand et comment chaque personne a accepté. Pour les messages qu’elle vise, la loi canadienne anti-pourriel exige de l’expéditeur qu’il prouve le consentement.
- **Des courriels qui arrivent.** Une liste de personnes qui ont demandé à vous lire rebondit généralement moins et est moins souvent signalée comme pourriel.
## Ce qui se passe quand elles confirment
1. **Elles sont ajoutées** Ou, si elles sont déjà dans vos contacts, Writ les retrouve et laisse leurs coordonnées telles quelles.
2. **Le consentement est noté** Dans leur historique de consentement, avec le formulaire d’où il vient.
3. **Les étiquettes sont ajoutées** Celles que vous avez choisies pour le formulaire, pour retrouver tous ceux qui se sont inscrits.
4. **Un mot de bienvenue, si vous le voulez** Activez le message de bienvenue automatique dans Courriel, et il part peu après la confirmation.
## Le même soin partout
Les événements, les quarts de bénévoles et les pétitions demandent aussi de confirmer par courriel. Répondre ou signer n’inscrit personne à vos courriels : seules les personnes qui cochent la case pour continuer à recevoir de vos nouvelles le sont.
## Et quand elles veulent partir
Chaque courriel a un lien de désabonnement qui fonctionne en un clic. Il retire aussitôt leur consentement aux courriels, et Writ ne leur écrira plus à moins qu’elles se réinscrivent.
Voyez [Formulaires d’inscription](/docs/signup-forms) et [Consentement](/docs/consent) pour en créer un.
`,
    },
  },
  {
    slug: "casework-that-doesnt-go-quiet",
    date: "2026-12-14",
    topic: "casework",
    art: "steps",
    en: {
      title: "Casework that doesn’t go quiet",
      description: "How Writ keeps every request in sight, from the first call to the answer, so nobody waits without hearing back.",
      body: `
An office can have many requests open at once: a pension that stopped, a passport that’s late, a landlord who won’t answer. Each one is a person waiting. Writ’s casework is built so none of them slips out of sight.
## One person, one case, one history
Every case belongs to one person and has its own number. It has a topic, the agency involved, a due date if there is one, and someone in charge. Every change goes into its history, so whoever picks it up can see what happened and when.
## Needs attention
A case needs attention when it is overdue, or when nothing has happened on it for 14 days. Casework gathers those cases in one place, and Home shows what needs you today. Turn on the automatic reminder, and the person in charge gets an email when one of their cases goes quiet.
## Email that files itself
Each workspace has its own private address for casework. Forward an agency’s email to it from your own address, with the case number in the subject, like **[Case #12]**, and it lands on the case with its attachments. Without a number, it waits for you to file it.
## Documents, checked first
Add PDFs and photos to a case. Each is scanned for malware before anyone can open it.
## When the person asks what you hold
An access report gathers their cases and notes with everything else Writ holds about them, on one page to print or save.
>! **Tip** Record consent to act on each case: a note that the person allows your office to speak for them.
Read the [Casework guide](/docs/casework) to open your first case.
`,
    },
    fr: {
      title: "Des dossiers qui ne tombent pas dans l’oubli",
      description: "Comment Writ garde chaque demande en vue, du premier appel à la réponse, pour que personne n’attende sans nouvelles.",
      body: `
Un bureau peut avoir beaucoup de demandes ouvertes à la fois : une pension qui s’est arrêtée, un passeport en retard, un propriétaire qui ne répond pas. Chacune est une personne qui attend. Les dossiers de Writ sont conçus pour qu’aucune ne sorte de votre vue.
## Une personne, un dossier, un historique
Chaque dossier appartient à une personne et a son propre numéro. Il a un sujet, l’organisme concerné, une échéance s’il y en a une, et une personne responsable. Chaque changement entre dans son historique : qui le reprend voit ce qui s’est passé, et quand.
## À surveiller
Un dossier est à surveiller quand il est en retard, ou quand rien ne s’y est passé depuis 14 jours. Dossiers rassemble ces dossiers au même endroit, et Accueil montre ce qui vous attend aujourd’hui. Activez le rappel automatique, et la personne responsable reçoit un courriel quand l’un de ses dossiers reste sans suivi.
## Des courriels qui se classent seuls
Chaque espace de travail a sa propre adresse privée pour les dossiers. Transférez-y le courriel d’un organisme depuis votre propre adresse, avec le numéro du dossier dans l’objet, comme **[Dossier no 12]**, et il arrive au dossier avec ses pièces jointes. Sans numéro, il attend que vous le classiez.
## Des documents vérifiés d’abord
Ajoutez des PDF et des photos à un dossier. Chacun est analysé pour détecter les logiciels malveillants avant que quiconque puisse l’ouvrir.
## Quand la personne demande ce que vous détenez
Un rapport d’accès rassemble ses dossiers et ses notes avec tout ce que Writ détient d’autre sur elle, sur une page à imprimer ou à enregistrer.
>! **Conseil** Notez le consentement à agir dans chaque dossier : une note indiquant que la personne autorise votre bureau à parler en son nom.
Lisez le [guide des dossiers](/docs/casework) pour ouvrir votre premier dossier.
`,
    },
  },
];

/** About how long a post takes to read, in whole minutes: 220 words a minute. */
export function readingMinutes(body: string): number {
  const words = body.replace(/[#>*!|[\]()-]/g, " ").split(/\s+/).filter(Boolean).length;
  return Math.max(1, Math.round(words / 220));
}

export const POST_SLUGS = posts.map((p) => p.slug);
