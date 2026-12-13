import type { Locale } from "@/i18n/routing";

// The use-case pages (/use-cases/<slug>), one per kind of organisation.
// Write only about what Writ has built for that kind (the packs in
// api/internal/tenants/packs.go): no pipelines or invoices for
// businesses, no payments anywhere (off until #123), and campaigns talk to
// us rather than sign up (decision 0067). Every name in a mock-up is
// fictional.

export const USE_CASE_SLUGS = ["offices", "campaigns", "advocacy", "charities", "businesses"] as const;
export type UseCaseSlug = (typeof USE_CASE_SLUGS)[number];

export type Icon = "briefcase" | "users" | "chat" | "mail" | "clipboard" | "calendar" | "list" | "shield" | "signature" | "globe" | "building" | "star" | "ledger" | "phone" | "bolt" | "home";

/** A row in a mock-up: a label, a value and, optionally, a small chip. */
type Row = { label: string; value: string; chip?: string };

type Text = {
  badge: string;
  title: string;
  sub: string;
  /** Four true facts: a short figure and what it counts. */
  stats: [string, string][];
  features: {
    eyebrow: string;
    title: string;
    body: string;
    bullets: string[];
    link: string;
    mock: { title: string; rows: Row[] };
  }[];
  marquee: { eyebrow: string; title: string; body: string; rows: [string[], string[]] };
  jobs: { eyebrow: string; title: string; cards: { title: string; desc: string }[] };
  faq: { q: string; a: string }[];
  closing: { title: string; sub: string };
};

export type UseCase = {
  slug: UseCaseSlug;
  /** Campaigns are not self-service: their buttons go to the contact page. */
  cta: "start" | "contact";
  /** Where each feature row's link goes. */
  featureLinks: string[];
  /** One icon for each of the six job cards. */
  icons: Icon[];
} & Record<Locale, Text>;

const sharedStatsEn: [string, string][] = [
  ["2", "Languages, English and French, in every screen and email."],
  ["4", "Roles, so each person sees only what their work needs."],
  ["0", "Records sold, shared or used for anything but your work."],
];
const sharedStatsFr: [string, string][] = [
  ["2", "Langues, le français et l’anglais, dans chaque écran et courriel."],
  ["4", "Rôles, pour que chacun ne voie que ce dont son travail a besoin."],
  ["0", "Dossier vendu, partagé ou utilisé à d’autres fins que votre travail."],
];

export const useCases: Record<UseCaseSlug, UseCase> = {
  offices: {
    slug: "offices",
    cta: "start",
    featureLinks: ["/features", "/security", "/features"],
    icons: ["briefcase", "mail", "home", "calendar", "list", "shield"],
    en: {
      badge: "Constituency offices",
      title: "Every constituent’s case, kept in one place.",
      sub: "Writ turns the calls, emails and letters that reach your office into cases your team can follow through, with consent and history recorded for every person.",
      stats: [["1", "Place for every case, from first call to closing."], ...sharedStatsEn],
      features: [
        {
          eyebrow: "Casework",
          title: "Cases that do not slip through.",
          body: "Open a case from a call, a visit or forwarded email. Writ numbers it, assigns it and flags it when it goes quiet or passes its due date.",
          bullets: ["Topics, assignees, due dates and agencies", "Forward an email to the case and its attachments follow", "Cases needing attention show up on Today"],
          link: "See casework",
          mock: {
            title: "Needs attention",
            rows: [
              { label: "#138 Immigration", value: "Quiet 15 days", chip: "Waiting" },
              { label: "#141 Housing", value: "Due today", chip: "Open" },
              { label: "#142 Pensions", value: "Due Friday", chip: "Open" },
            ],
          },
        },
        {
          eyebrow: "Privacy",
          title: "Ready for an access request.",
          body: "Every change to consent is kept, every sensitive action is in the activity log, and an access report gathers what Writ holds about a person in one printable page.",
          bullets: ["Consent per person and per channel", "An activity log owners can read", "Erasure on request, kept from coming back"],
          link: "How Writ protects data",
          mock: {
            title: "Access report · Jordan Lee",
            rows: [
              { label: "Details and consent", value: "4 channels" },
              { label: "Cases", value: "2, with notes" },
              { label: "Mailings sent", value: "6" },
            ],
          },
        },
        {
          eyebrow: "Apart from campaigns",
          title: "Office data stays in the office.",
          body: "Writ will not move an office’s people into a campaign. Exports from an office are marked, and a campaign workspace refuses to import them.",
          bullets: ["Each workspace is sealed from every other", "Office exports refuse to load into campaigns", "Only owners and admins can export"],
          link: "See the features",
          mock: {
            title: "Import into a campaign",
            rows: [
              { label: "office-export.csv", value: "Refused", chip: "Office file" },
              { label: "Reason", value: "Office and campaign data never mix" },
            ],
          },
        },
      ],
      marquee: {
        eyebrow: "Both languages",
        title: "English and French, side by side.",
        body: "Write each mailing and form in one language or both. Every person keeps the language they prefer, and Writ’s own screens and emails work in either.",
        rows: [
          ["Your case is open", "We called you back", "Your file is closed", "Thank you for writing", "Office hours this week", "Your meeting is booked"],
          ["Votre dossier est ouvert", "Nous vous avons rappelé", "Votre dossier est fermé", "Merci de nous avoir écrit", "Heures de bureau cette semaine", "Votre rendez-vous est fixé"],
        ],
      },
      jobs: {
        eyebrow: "Made for an office",
        title: "The work of a constituency office, in one tool.",
        cards: [
          { title: "Casework", desc: "Follow every request from first contact to closing." },
          { title: "Correspondence", desc: "Bilingual mailings to the people who asked to hear from you." },
          { title: "Households", desc: "People grouped by address, moved together when they move." },
          { title: "Events", desc: "Town halls and open houses, with places and reminders." },
          { title: "Lists", desc: "Saved filters by riding, language, tag or consent." },
          { title: "Your team", desc: "Owners, admins, staff and volunteers, each with their own view." },
        ],
      },
      faq: [
        { q: "Can staff see every case?", a: "Staff can open and work cases. Deleting cases and managing topics is for owners and admins, and volunteers see only the lists assigned to them." },
        { q: "Does Writ work for provincial and federal offices?", a: "Yes. Writ keeps no jurisdiction in its data, so the same tools serve a federal, provincial or municipal office." },
        { q: "Where is our data kept?", a: "In Canada, on Amazon Web Services in Montréal (ca-central-1). We never sell it or use it for anything but running Writ for you." },
        { q: "Can we bring in our existing spreadsheet?", a: "Yes. Import a CSV, check the mapping and preview it, then commit. You can undo an import if it was wrong." },
        { q: "What happens when a staff member leaves?", a: "Remove them from the team. Their access ends at once, and they are taken off every list and open task." },
      ],
      closing: { title: "Give your office one place for every case.", sub: "Start with your team and your existing contacts, and be working in an afternoon." },
    },
    fr: {
      badge: "Bureaux de circonscription",
      title: "Le dossier de chaque citoyen, au même endroit.",
      sub: "Writ transforme les appels, courriels et lettres qui arrivent à votre bureau en dossiers que votre équipe peut suivre, avec le consentement et l’historique de chaque personne.",
      stats: [["1", "Seul endroit pour chaque dossier, du premier appel à la fermeture."], ...sharedStatsFr],
      features: [
        {
          eyebrow: "Gestion des dossiers",
          title: "Des dossiers qui ne se perdent pas.",
          body: "Ouvrez un dossier à partir d’un appel, d’une visite ou d’un courriel transféré. Writ le numérote, le confie et le signale lorsqu’il stagne ou dépasse son échéance.",
          bullets: ["Sujets, responsables, échéances et organismes", "Transférez un courriel au dossier, ses pièces jointes suivent", "Les dossiers à surveiller apparaissent dans Aujourd’hui"],
          link: "Voir la gestion des dossiers",
          mock: {
            title: "À surveiller",
            rows: [
              { label: "No 138 Immigration", value: "Sans suivi depuis 15 jours", chip: "En attente" },
              { label: "No 141 Logement", value: "Échéance aujourd’hui", chip: "Ouvert" },
              { label: "No 142 Pensions", value: "Échéance vendredi", chip: "Ouvert" },
            ],
          },
        },
        {
          eyebrow: "Vie privée",
          title: "Prêt pour une demande d’accès.",
          body: "Chaque changement de consentement est conservé, chaque action sensible figure au journal d’activité, et un rapport d’accès rassemble ce que Writ détient sur une personne en une page à imprimer.",
          bullets: ["Consentement par personne et par canal", "Un journal d’activité que les propriétaires peuvent lire", "Effacement sur demande, sans retour possible"],
          link: "Comment Writ protège les données",
          mock: {
            title: "Rapport d’accès · Jordan Lee",
            rows: [
              { label: "Coordonnées et consentement", value: "4 canaux" },
              { label: "Dossiers", value: "2, avec notes" },
              { label: "Envois reçus", value: "6" },
            ],
          },
        },
        {
          eyebrow: "À l’écart des campagnes",
          title: "Les données du bureau restent au bureau.",
          body: "Writ ne déplace jamais les personnes d’un bureau vers une campagne. Les exportations d’un bureau sont marquées, et un espace de campagne refuse de les importer.",
          bullets: ["Chaque espace de travail est isolé des autres", "Les exportations d’un bureau sont refusées par les campagnes", "Seuls les propriétaires et administrateurs peuvent exporter"],
          link: "Voir les fonctionnalités",
          mock: {
            title: "Importation dans une campagne",
            rows: [
              { label: "export-bureau.csv", value: "Refusé", chip: "Fichier de bureau" },
              { label: "Motif", value: "Les données d’un bureau et d’une campagne ne se mélangent jamais" },
            ],
          },
        },
      ],
      marquee: {
        eyebrow: "Deux langues",
        title: "Le français et l’anglais, côte à côte.",
        body: "Rédigez chaque envoi et formulaire dans une langue ou les deux. Chaque personne garde sa langue préférée, et les écrans et courriels de Writ fonctionnent dans l’une comme dans l’autre.",
        rows: [
          ["Votre dossier est ouvert", "Nous vous avons rappelé", "Votre dossier est fermé", "Merci de nous avoir écrit", "Heures de bureau cette semaine", "Votre rendez-vous est fixé"],
          ["Your case is open", "We called you back", "Your file is closed", "Thank you for writing", "Office hours this week", "Your meeting is booked"],
        ],
      },
      jobs: {
        eyebrow: "Conçu pour un bureau",
        title: "Le travail d’un bureau de circonscription, dans un seul outil.",
        cards: [
          { title: "Dossiers", desc: "Suivez chaque demande du premier contact à la fermeture." },
          { title: "Correspondance", desc: "Des envois bilingues aux personnes qui ont demandé à vous lire." },
          { title: "Ménages", desc: "Les personnes regroupées par adresse, déménagées ensemble." },
          { title: "Événements", desc: "Assemblées publiques et portes ouvertes, avec places et rappels." },
          { title: "Listes", desc: "Des filtres enregistrés par circonscription, langue, étiquette ou consentement." },
          { title: "Votre équipe", desc: "Propriétaires, administrateurs, personnel et bénévoles, chacun avec sa vue." },
        ],
      },
      faq: [
        { q: "Le personnel voit-il tous les dossiers?", a: "Le personnel peut ouvrir et traiter les dossiers. Supprimer des dossiers et gérer les sujets revient aux propriétaires et administrateurs, et les bénévoles ne voient que les listes qui leur sont confiées." },
        { q: "Writ convient-il aux bureaux provinciaux et fédéraux?", a: "Oui. Writ n’enregistre aucun palier de gouvernement dans ses données : les mêmes outils servent un bureau fédéral, provincial ou municipal." },
        { q: "Où nos données sont-elles conservées?", a: "Au Canada, chez Amazon Web Services à Montréal (ca-central-1). Nous ne les vendons jamais et ne les utilisons qu’à faire fonctionner Writ pour vous." },
        { q: "Pouvons-nous importer notre tableur actuel?", a: "Oui. Importez un fichier CSV, vérifiez la correspondance et l’aperçu, puis confirmez. Vous pouvez annuler une importation erronée." },
        { q: "Que se passe-t-il quand un membre du personnel part?", a: "Retirez-le de l’équipe. Son accès prend fin aussitôt, et il est retiré de chaque liste et de chaque tâche ouverte." },
      ],
      closing: { title: "Donnez à votre bureau un seul endroit pour chaque dossier.", sub: "Commencez avec votre équipe et vos contacts actuels, et soyez à l’œuvre en un après-midi." },
    },
  },
  campaigns: {
    slug: "campaigns",
    cta: "contact",
    featureLinks: ["/features", "/features", "/features"],
    icons: ["list", "users", "mail", "signature", "calendar", "globe"],
    en: {
      badge: "Campaigns",
      title: "Every supporter, door and signup, in step.",
      sub: "Writ keeps your supporters, volunteers and lists together, so the people knocking on doors and the people sending email work from the same record.",
      stats: [["1", "Record for each supporter, shared by the whole team."], ...sharedStatsEn],
      features: [
        {
          eyebrow: "Lists and volunteers",
          title: "Give each volunteer just their list.",
          body: "Save a list by tag, language, postal code or consent, and assign it. A volunteer sees the people on their lists and nothing else.",
          bullets: ["Lists stay current as people change", "Volunteers see only what is assigned to them", "Riding maps show where your supporters live"],
          link: "See lists",
          mock: {
            title: "Ward 4 canvass",
            rows: [
              { label: "People", value: "214" },
              { label: "Assigned to", value: "Alex, Morgan" },
              { label: "Filter", value: "Postal code K1S", chip: "Live" },
            ],
          },
        },
        {
          eyebrow: "Email",
          title: "Mailings that respect every opt-out.",
          body: "Write in English, French or both, test two subjects on a large audience, and schedule the send. Writ leaves out anyone who opted out, bounced or complained.",
          bullets: ["A/B test of subjects on 1,000 people or more", "Scheduled sends, checked again at send time", "One-click unsubscribe in every mailing"],
          link: "See email",
          mock: {
            title: "Subject test",
            rows: [
              { label: "A · Join us Saturday", value: "4.1% clicked" },
              { label: "B · Your street, this weekend", value: "5.3% clicked", chip: "Winner" },
            ],
          },
        },
        {
          eyebrow: "Petitions and events",
          title: "Turn interest into a name and an answer.",
          body: "Open a petition or an event with its own page in both languages. Signatures and answers are confirmed by email, and only those who agree are kept informed.",
          bullets: ["Petitions with a goal and a live count", "Events with places, a waitlist and reminders", "Both can sit on your own website"],
          link: "See petitions",
          mock: {
            title: "Petition · Safer crossings",
            rows: [
              { label: "Signatures", value: "1,284 of 2,000" },
              { label: "This week", value: "+312", chip: "Open" },
            ],
          },
        },
      ],
      marquee: {
        eyebrow: "Tags that fit",
        title: "Sort supporters your way.",
        body: "Tag people as you meet them, then build lists from any mix of tags, language, consent and place. Rename and merge tags as your campaign grows.",
        rows: [
          ["Lawn sign", "Volunteer", "Donor", "Phone bank", "Door knocked", "Event RSVP"],
          ["Pancarte", "Bénévole", "Donateur", "Appels", "Porte frappée", "Présence confirmée"],
        ],
      },
      jobs: {
        eyebrow: "Made for a campaign",
        title: "From the first door to the last day.",
        cards: [
          { title: "Lists", desc: "Saved filters, assigned to the volunteers who work them." },
          { title: "Volunteers", desc: "Each one sees only the people they are asked to reach." },
          { title: "Email", desc: "Bilingual mailings with subject tests and scheduled sends." },
          { title: "Petitions", desc: "A page to sign, confirmed by email, with a live count." },
          { title: "Events", desc: "Rallies and meetings with places, waitlists and reminders." },
          { title: "Social", desc: "Facebook and Instagram messages in one shared inbox." },
        ],
      },
      faq: [
        { q: "Can we sign up ourselves?", a: "Campaign workspaces are set up with us rather than by sign-up. Write to us and we will set yours up." },
        { q: "Can a campaign use an office’s data?", a: "No. Writ refuses to import an office’s export into a campaign, and nothing moves office people into a campaign." },
        { q: "What does a volunteer see?", a: "Only the lists an owner, admin or staff member assigns to them, and the people on those lists." },
        { q: "Do opted-out people get our mailings?", a: "Never. Sending leaves out anyone who opted out, bounced or complained, and every mailing has a one-click unsubscribe." },
        { q: "Is Writ partisan?", a: "No. Writ serves every party and people of no party at all, and each workspace is sealed from every other." },
      ],
      closing: { title: "Run your campaign from one record.", sub: "Tell us about your campaign and we will set up your workspace with you." },
    },
    fr: {
      badge: "Campagnes",
      title: "Chaque sympathisant, porte et inscription, au même pas.",
      sub: "Writ réunit vos sympathisants, vos bénévoles et vos listes, pour que celles et ceux qui font du porte-à-porte et ceux qui envoient les courriels travaillent à partir de la même fiche.",
      stats: [["1", "Fiche par sympathisant, partagée par toute l’équipe."], ...sharedStatsFr],
      features: [
        {
          eyebrow: "Listes et bénévoles",
          title: "À chaque bénévole, sa liste.",
          body: "Enregistrez une liste par étiquette, langue, code postal ou consentement, puis confiez-la. Un bénévole voit les personnes de ses listes, et rien d’autre.",
          bullets: ["Les listes restent à jour quand les gens changent", "Les bénévoles ne voient que ce qui leur est confié", "Les cartes des circonscriptions montrent où vivent vos sympathisants"],
          link: "Voir les listes",
          mock: {
            title: "Porte-à-porte, quartier 4",
            rows: [
              { label: "Personnes", value: "214" },
              { label: "Confiée à", value: "Alex, Morgan" },
              { label: "Filtre", value: "Code postal K1S", chip: "À jour" },
            ],
          },
        },
        {
          eyebrow: "Courriel",
          title: "Des envois qui respectent chaque désabonnement.",
          body: "Écrivez en français, en anglais ou les deux, testez deux objets sur un large public et planifiez l’envoi. Writ exclut toute personne désabonnée, en échec de livraison ou qui s’est plainte.",
          bullets: ["Test A/B des objets sur 1 000 personnes ou plus", "Envois planifiés, vérifiés de nouveau à l’heure prévue", "Désabonnement en un clic dans chaque envoi"],
          link: "Voir le courriel",
          mock: {
            title: "Test d’objet",
            rows: [
              { label: "A · Joignez-vous à nous samedi", value: "4,1 % de clics" },
              { label: "B · Votre rue, ce week-end", value: "5,3 % de clics", chip: "Gagnant" },
            ],
          },
        },
        {
          eyebrow: "Pétitions et événements",
          title: "Transformez l’intérêt en nom et en réponse.",
          body: "Ouvrez une pétition ou un événement avec sa propre page dans les deux langues. Les signatures et les réponses sont confirmées par courriel, et seules les personnes qui l’acceptent restent informées.",
          bullets: ["Pétitions avec un objectif et un compteur en direct", "Événements avec places, liste d’attente et rappels", "Les deux s’intègrent à votre site"],
          link: "Voir les pétitions",
          mock: {
            title: "Pétition · Traverses plus sûres",
            rows: [
              { label: "Signatures", value: "1 284 sur 2 000" },
              { label: "Cette semaine", value: "+312", chip: "Ouverte" },
            ],
          },
        },
      ],
      marquee: {
        eyebrow: "Des étiquettes sur mesure",
        title: "Classez vos sympathisants à votre façon.",
        body: "Étiquetez les gens au fil des rencontres, puis créez des listes à partir de n’importe quel mélange d’étiquettes, de langue, de consentement et de lieu. Renommez et fusionnez les étiquettes à mesure que votre campagne grandit.",
        rows: [
          ["Pancarte", "Bénévole", "Donateur", "Appels", "Porte frappée", "Présence confirmée"],
          ["Lawn sign", "Volunteer", "Donor", "Phone bank", "Door knocked", "Event RSVP"],
        ],
      },
      jobs: {
        eyebrow: "Conçu pour une campagne",
        title: "De la première porte au dernier jour.",
        cards: [
          { title: "Listes", desc: "Des filtres enregistrés, confiés aux bénévoles qui les travaillent." },
          { title: "Bénévoles", desc: "Chacun ne voit que les personnes qu’on lui demande de joindre." },
          { title: "Courriel", desc: "Des envois bilingues avec tests d’objet et envois planifiés." },
          { title: "Pétitions", desc: "Une page à signer, confirmée par courriel, avec un compteur en direct." },
          { title: "Événements", desc: "Rassemblements et réunions avec places, listes d’attente et rappels." },
          { title: "Réseaux sociaux", desc: "Les messages Facebook et Instagram dans une boîte partagée." },
        ],
      },
      faq: [
        { q: "Pouvons-nous nous inscrire nous-mêmes?", a: "Les espaces de campagne se créent avec nous plutôt que par inscription. Écrivez-nous et nous créerons le vôtre." },
        { q: "Une campagne peut-elle utiliser les données d’un bureau?", a: "Non. Writ refuse d’importer l’exportation d’un bureau dans une campagne, et rien ne déplace les personnes d’un bureau vers une campagne." },
        { q: "Que voit un bénévole?", a: "Seulement les listes qu’un propriétaire, un administrateur ou un membre du personnel lui confie, et les personnes de ces listes." },
        { q: "Les personnes désabonnées reçoivent-elles nos envois?", a: "Jamais. L’envoi exclut toute personne désabonnée, en échec de livraison ou qui s’est plainte, et chaque envoi permet de se désabonner en un clic." },
        { q: "Writ est-il partisan?", a: "Non. Writ sert tous les partis et les personnes sans parti, et chaque espace de travail est isolé des autres." },
      ],
      closing: { title: "Menez votre campagne à partir d’une seule fiche.", sub: "Parlez-nous de votre campagne et nous créerons votre espace de travail avec vous." },
    },
  },
  advocacy: {
    slug: "advocacy",
    cta: "start",
    featureLinks: ["/features", "/features", "/features"],
    icons: ["signature", "users", "mail", "calendar", "star", "chat"],
    en: {
      badge: "Advocacy groups",
      title: "Every signature, member and supporter, behind your cause.",
      sub: "Writ brings your petitions, members, volunteers and email together, so the people who back your cause hear from you and can do more.",
      stats: [["1", "Record for each supporter, signature and membership."], ...sharedStatsEn],
      features: [
        {
          eyebrow: "Petitions",
          title: "A petition people can trust.",
          body: "Give each petition its own page in both languages, or put it on your website. A signature counts once confirmed by email, and you print the sheet when it goes on paper.",
          bullets: ["A goal and a count you can show or hide", "Signatures confirmed by email", "Printable signature sheets"],
          link: "See petitions",
          mock: {
            title: "Clean water now",
            rows: [
              { label: "Confirmed", value: "1,284" },
              { label: "Waiting for email", value: "57" },
              { label: "Status", value: "Open until 31 January", chip: "Open" },
            ],
          },
        },
        {
          eyebrow: "Members",
          title: "Members who know where they stand.",
          body: "Define membership types and terms, record renewals, and let Writ remind members before their membership ends. Today shows who is ending and who has lapsed.",
          bullets: ["Terms of 1 to 24 months, or for life", "Reminders 30 days before and on the last day", "Status worked out on your clock, never by hand"],
          link: "See memberships",
          mock: {
            title: "Memberships",
            rows: [
              { label: "Active", value: "412" },
              { label: "Ending this month", value: "18", chip: "Ending" },
              { label: "Lapsed", value: "9" },
            ],
          },
        },
        {
          eyebrow: "Volunteers",
          title: "Shifts that fill themselves.",
          body: "Post a shift with its place, time and skills wanted. People sign up from its page, confirm by email, and the hours are logged when they attend.",
          bullets: ["Public shift pages in both languages", "Skills and availability for every volunteer", "Hours logged when someone attends"],
          link: "See volunteering",
          mock: {
            title: "River clean-up · Saturday",
            rows: [
              { label: "Places", value: "11 of 15" },
              { label: "Skills wanted", value: "First aid" },
              { label: "Time", value: "9 to 12", chip: "Public" },
            ],
          },
        },
      ],
      marquee: {
        eyebrow: "Every way to help",
        title: "One supporter, many ways to act.",
        body: "Someone who signs today can volunteer next month and renew as a member next year. Writ keeps it all on one person, with their consent for each channel.",
        rows: [
          ["Signed", "Volunteered", "Member", "Came to an event", "Shared the petition", "Asked to hear more"],
          ["A signé", "Bénévole", "Membre", "Présent à un événement", "A partagé la pétition", "Veut en savoir plus"],
        ],
      },
      jobs: {
        eyebrow: "Made for a cause",
        title: "Everything a movement does between the big days.",
        cards: [
          { title: "Petitions", desc: "Pages to sign, confirmed by email, ready to print." },
          { title: "Members", desc: "Types, terms, renewals and reminders." },
          { title: "Email", desc: "Bilingual mailings to the people who opted in." },
          { title: "Events", desc: "Meetings and actions with places and reminders." },
          { title: "Volunteers", desc: "Shifts, skills, availability and hours." },
          { title: "Social", desc: "Facebook and Instagram messages in one inbox." },
        ],
      },
      faq: [
        { q: "Does a signature add someone to our mailing list?", a: "Only if they tick the box to be kept informed. Otherwise Writ records the signature and nothing more." },
        { q: "Can a petition sit on our own website?", a: "Yes. Each petition has a page you can link to and a version you can place on your website." },
        { q: "How are membership renewals counted?", a: "Record a term by hand when someone renews. Writ works out each member’s status from their terms, on your workspace’s clock." },
        { q: "Can volunteers sign up without an account?", a: "Yes. A public shift page takes their name and email, holds a place for 24 hours and confirms it by email." },
        { q: "Where is our data kept?", a: "In Canada, on Amazon Web Services in Montréal (ca-central-1). We never sell it or share it." },
      ],
      closing: { title: "Give your cause one place for every supporter.", sub: "Start with your petition, your members or your volunteers, and add the rest as you go." },
    },
    fr: {
      badge: "Groupes de défense d’intérêts",
      title: "Chaque signature, membre et sympathisant, derrière votre cause.",
      sub: "Writ réunit vos pétitions, vos membres, vos bénévoles et vos courriels, pour que celles et ceux qui soutiennent votre cause aient de vos nouvelles et puissent en faire plus.",
      stats: [["1", "Fiche pour chaque sympathisant, signature et adhésion."], ...sharedStatsFr],
      features: [
        {
          eyebrow: "Pétitions",
          title: "Une pétition digne de confiance.",
          body: "Donnez à chaque pétition sa propre page dans les deux langues, ou intégrez-la à votre site. Une signature compte une fois confirmée par courriel, et vous imprimez la feuille quand il la faut sur papier.",
          bullets: ["Un objectif et un compteur à afficher ou non", "Signatures confirmées par courriel", "Feuilles de signatures à imprimer"],
          link: "Voir les pétitions",
          mock: {
            title: "De l’eau propre maintenant",
            rows: [
              { label: "Confirmées", value: "1 284" },
              { label: "En attente du courriel", value: "57" },
              { label: "Statut", value: "Ouverte jusqu’au 31 janvier", chip: "Ouverte" },
            ],
          },
        },
        {
          eyebrow: "Membres",
          title: "Des membres qui savent où ils en sont.",
          body: "Définissez les types et durées d’adhésion, enregistrez les renouvellements, et laissez Writ rappeler aux membres la fin de leur adhésion. Aujourd’hui montre qui arrive à échéance et qui est expiré.",
          bullets: ["Durées de 1 à 24 mois, ou à vie", "Rappels 30 jours avant et le dernier jour", "Statut calculé selon votre fuseau, jamais à la main"],
          link: "Voir les adhésions",
          mock: {
            title: "Adhésions",
            rows: [
              { label: "Actives", value: "412" },
              { label: "Échéance ce mois-ci", value: "18", chip: "À échéance" },
              { label: "Expirées", value: "9" },
            ],
          },
        },
        {
          eyebrow: "Bénévoles",
          title: "Des quarts qui se remplissent tout seuls.",
          body: "Publiez un quart avec son lieu, son horaire et les compétences recherchées. Les gens s’inscrivent depuis sa page, confirment par courriel, et les heures sont inscrites quand ils sont présents.",
          bullets: ["Pages publiques de quarts dans les deux langues", "Compétences et disponibilités de chaque bénévole", "Heures inscrites à la présence"],
          link: "Voir le bénévolat",
          mock: {
            title: "Nettoyage de la rivière · Samedi",
            rows: [
              { label: "Places", value: "11 sur 15" },
              { label: "Compétences recherchées", value: "Premiers soins" },
              { label: "Horaire", value: "9 h à 12 h", chip: "Public" },
            ],
          },
        },
      ],
      marquee: {
        eyebrow: "Toutes les façons d’aider",
        title: "Un sympathisant, mille façons d’agir.",
        body: "Une personne qui signe aujourd’hui peut faire du bénévolat le mois prochain et renouveler son adhésion l’an prochain. Writ conserve tout sur une seule fiche, avec son consentement pour chaque canal.",
        rows: [
          ["A signé", "Bénévole", "Membre", "Présent à un événement", "A partagé la pétition", "Veut en savoir plus"],
          ["Signed", "Volunteered", "Member", "Came to an event", "Shared the petition", "Asked to hear more"],
        ],
      },
      jobs: {
        eyebrow: "Conçu pour une cause",
        title: "Tout ce que fait un mouvement entre les grandes journées.",
        cards: [
          { title: "Pétitions", desc: "Des pages à signer, confirmées par courriel, prêtes à imprimer." },
          { title: "Membres", desc: "Types, durées, renouvellements et rappels." },
          { title: "Courriel", desc: "Des envois bilingues aux personnes qui y ont consenti." },
          { title: "Événements", desc: "Réunions et actions avec places et rappels." },
          { title: "Bénévoles", desc: "Quarts, compétences, disponibilités et heures." },
          { title: "Réseaux sociaux", desc: "Les messages Facebook et Instagram dans une seule boîte." },
        ],
      },
      faq: [
        { q: "Une signature ajoute-t-elle quelqu’un à notre liste d’envoi?", a: "Seulement si la personne coche la case pour rester informée. Sinon, Writ enregistre la signature, rien de plus." },
        { q: "Une pétition peut-elle figurer sur notre site?", a: "Oui. Chaque pétition a une page à partager et une version à intégrer à votre site." },
        { q: "Comment les renouvellements sont-ils comptés?", a: "Inscrivez une période à la main lorsqu’une personne renouvelle. Writ calcule le statut de chaque membre à partir de ses périodes, selon le fuseau de votre espace de travail." },
        { q: "Les bénévoles peuvent-ils s’inscrire sans compte?", a: "Oui. Une page publique de quart prend leur nom et leur courriel, réserve une place pendant 24 heures et la confirme par courriel." },
        { q: "Où nos données sont-elles conservées?", a: "Au Canada, chez Amazon Web Services à Montréal (ca-central-1). Nous ne les vendons ni ne les partageons jamais." },
      ],
      closing: { title: "Donnez à votre cause un seul endroit pour chaque sympathisant.", sub: "Commencez par votre pétition, vos membres ou vos bénévoles, et ajoutez le reste au fil du temps." },
    },
  },
  charities: {
    slug: "charities",
    cta: "start",
    featureLinks: ["/features", "/features", "/security"],
    icons: ["star", "calendar", "users", "mail", "signature", "shield"],
    en: {
      badge: "Charities",
      title: "Every volunteer, member and supporter, cared for.",
      sub: "Writ keeps your volunteers’ shifts, your members and your supporters in one place, so a small team can look after a lot of people.",
      stats: [["1", "Record for each volunteer, member and supporter."], ...sharedStatsEn],
      features: [
        {
          eyebrow: "Volunteers",
          title: "Rosters without the spreadsheet.",
          body: "Post shifts with their place, time, spots and skills wanted. Volunteers sign up from a public page, and attending logs their hours.",
          bullets: ["Places held for 24 hours until confirmed", "Mark attended or no-show in a tap", "Each volunteer’s skills and availability"],
          link: "See volunteering",
          mock: {
            title: "This week’s shifts",
            rows: [
              { label: "Sort · Saturday", value: "6 of 8", chip: "Open" },
              { label: "Delivery · Sunday", value: "4 of 4", chip: "Full" },
              { label: "Front desk · Monday", value: "1 of 2", chip: "Open" },
            ],
          },
        },
        {
          eyebrow: "Members",
          title: "Renewals that do not depend on memory.",
          body: "Set up membership types with their terms and prices, and Writ reminds members before they end. See who is ending and who has lapsed on Today.",
          bullets: ["Types with a term of 1 to 24 months or for life", "Reminders before the end and on the last day", "Every cancellation kept on the person’s timeline"],
          link: "See memberships",
          mock: {
            title: "Memberships",
            rows: [
              { label: "Friends of the food bank", value: "238 active" },
              { label: "Ending in 30 days", value: "12", chip: "Ending" },
            ],
          },
        },
        {
          eyebrow: "Privacy",
          title: "Care for people’s information too.",
          body: "Consent is recorded per person and per channel, sensitive actions are logged, and a possible breach can be reported and worked through step by step.",
          bullets: ["Access reports in one printable page", "A breach record to work through with your owners", "Data kept in Canada, never sold"],
          link: "How Writ protects data",
          mock: {
            title: "Consent · Robin Park",
            rows: [
              { label: "Email", value: "Opted in", chip: "Yes" },
              { label: "Phone", value: "No answer recorded" },
              { label: "Mail", value: "Opted out", chip: "No" },
            ],
          },
        },
      ],
      marquee: {
        eyebrow: "Skills on hand",
        title: "Know who can help with what.",
        body: "Record each volunteer’s skills and availability, ask for skills on a shift, and find the right people when you need them.",
        rows: [
          ["First aid", "Driving", "Food handling", "Translation", "Tutoring", "Front desk"],
          ["Premiers soins", "Conduite", "Manipulation des aliments", "Traduction", "Tutorat", "Accueil"],
        ],
      },
      jobs: {
        eyebrow: "Made for a charity",
        title: "The everyday work behind the good work.",
        cards: [
          { title: "Volunteers", desc: "Shifts, sign-ups, attendance and hours." },
          { title: "Events", desc: "Fundraisers and open days with places and reminders." },
          { title: "Members", desc: "Types, terms, renewals and reminders." },
          { title: "Email", desc: "Bilingual newsletters to the people who opted in." },
          { title: "Petitions", desc: "Pages to sign when you speak up for your cause." },
          { title: "Privacy", desc: "Consent, access reports and breach records." },
        ],
      },
      faq: [
        { q: "Can Writ issue tax receipts?", a: "Not yet. Official donation receipts are not built, so keep issuing them as you do today." },
        { q: "Do volunteers need an account?", a: "No. They sign up for a shift from its public page and confirm by email. Only your team signs in to Writ." },
        { q: "Can a small team run it?", a: "Yes. Writ starts with the sections that fit a charity, and a getting-started checklist walks you through the first steps." },
        { q: "Will people we email have agreed to it?", a: "Mailings go only to people who opted in, and every one has a one-click unsubscribe." },
        { q: "Where is our data kept?", a: "In Canada, on Amazon Web Services in Montréal (ca-central-1). We never sell it or share it." },
      ],
      closing: { title: "Give your charity one place for every person you serve.", sub: "Start with your volunteers or your members, and bring in the rest when you are ready." },
    },
    fr: {
      badge: "Organismes de bienfaisance",
      title: "Chaque bénévole, membre et sympathisant, bien entouré.",
      sub: "Writ réunit les quarts de vos bénévoles, vos membres et vos sympathisants au même endroit, pour qu’une petite équipe puisse prendre soin de beaucoup de monde.",
      stats: [["1", "Fiche pour chaque bénévole, membre et sympathisant."], ...sharedStatsFr],
      features: [
        {
          eyebrow: "Bénévoles",
          title: "Des horaires sans tableur.",
          body: "Publiez des quarts avec leur lieu, leur horaire, leurs places et les compétences recherchées. Les bénévoles s’inscrivent depuis une page publique, et leur présence inscrit leurs heures.",
          bullets: ["Places réservées 24 heures jusqu’à confirmation", "Présent ou absent en un geste", "Compétences et disponibilités de chaque bénévole"],
          link: "Voir le bénévolat",
          mock: {
            title: "Quarts de la semaine",
            rows: [
              { label: "Tri · Samedi", value: "6 sur 8", chip: "Ouvert" },
              { label: "Livraison · Dimanche", value: "4 sur 4", chip: "Complet" },
              { label: "Accueil · Lundi", value: "1 sur 2", chip: "Ouvert" },
            ],
          },
        },
        {
          eyebrow: "Membres",
          title: "Des renouvellements qui ne reposent pas sur la mémoire.",
          body: "Créez des types d’adhésion avec leur durée et leur prix, et Writ rappelle aux membres la fin de leur adhésion. Voyez qui arrive à échéance et qui est expiré dans Aujourd’hui.",
          bullets: ["Types d’une durée de 1 à 24 mois ou à vie", "Rappels avant la fin et le dernier jour", "Chaque annulation conservée dans l’historique de la personne"],
          link: "Voir les adhésions",
          mock: {
            title: "Adhésions",
            rows: [
              { label: "Amis de la banque alimentaire", value: "238 actives" },
              { label: "Échéance dans 30 jours", value: "12", chip: "À échéance" },
            ],
          },
        },
        {
          eyebrow: "Vie privée",
          title: "Prenez soin des renseignements aussi.",
          body: "Le consentement est enregistré par personne et par canal, les actions sensibles sont journalisées, et une atteinte possible peut être signalée et traitée étape par étape.",
          bullets: ["Rapports d’accès en une page à imprimer", "Un registre d’atteintes à traiter avec vos propriétaires", "Données conservées au Canada, jamais vendues"],
          link: "Comment Writ protège les données",
          mock: {
            title: "Consentement · Robin Park",
            rows: [
              { label: "Courriel", value: "Consenti", chip: "Oui" },
              { label: "Téléphone", value: "Aucune réponse inscrite" },
              { label: "Courrier", value: "Retiré", chip: "Non" },
            ],
          },
        },
      ],
      marquee: {
        eyebrow: "Les compétences à portée de main",
        title: "Sachez qui peut aider à quoi.",
        body: "Inscrivez les compétences et disponibilités de chaque bénévole, demandez des compétences pour un quart, et trouvez les bonnes personnes au bon moment.",
        rows: [
          ["Premiers soins", "Conduite", "Manipulation des aliments", "Traduction", "Tutorat", "Accueil"],
          ["First aid", "Driving", "Food handling", "Translation", "Tutoring", "Front desk"],
        ],
      },
      jobs: {
        eyebrow: "Conçu pour un organisme",
        title: "Le travail de tous les jours derrière le bien que vous faites.",
        cards: [
          { title: "Bénévoles", desc: "Quarts, inscriptions, présences et heures." },
          { title: "Événements", desc: "Collectes de fonds et portes ouvertes avec places et rappels." },
          { title: "Membres", desc: "Types, durées, renouvellements et rappels." },
          { title: "Courriel", desc: "Des infolettres bilingues aux personnes qui y ont consenti." },
          { title: "Pétitions", desc: "Des pages à signer quand vous défendez votre cause." },
          { title: "Vie privée", desc: "Consentement, rapports d’accès et registre d’atteintes." },
        ],
      },
      faq: [
        { q: "Writ peut-il émettre des reçus fiscaux?", a: "Pas encore. Les reçus officiels de dons ne sont pas construits : continuez de les émettre comme aujourd’hui." },
        { q: "Les bénévoles ont-ils besoin d’un compte?", a: "Non. Ils s’inscrivent à un quart depuis sa page publique et confirment par courriel. Seule votre équipe se connecte à Writ." },
        { q: "Une petite équipe peut-elle s’en servir?", a: "Oui. Writ démarre avec les sections qui conviennent à un organisme, et une liste de premiers pas vous guide." },
        { q: "Les personnes à qui nous écrivons y auront-elles consenti?", a: "Les envois ne vont qu’aux personnes qui y ont consenti, et chacun permet de se désabonner en un clic." },
        { q: "Où nos données sont-elles conservées?", a: "Au Canada, chez Amazon Web Services à Montréal (ca-central-1). Nous ne les vendons ni ne les partageons jamais." },
      ],
      closing: { title: "Donnez à votre organisme un seul endroit pour chaque personne que vous servez.", sub: "Commencez par vos bénévoles ou vos membres, et ajoutez le reste quand vous serez prêts." },
    },
  },
  businesses: {
    slug: "businesses",
    cta: "start",
    featureLinks: ["/features", "/features", "/features"],
    icons: ["building", "chat", "clipboard", "mail", "calendar", "bolt"],
    en: {
      badge: "Businesses",
      title: "Every customer and conversation, followed up.",
      sub: "Writ keeps your customers, the companies they work for and every message in one place, so nothing your team promised gets forgotten.",
      stats: [["1", "Timeline for each customer: calls, emails and messages."], ...sharedStatsEn],
      features: [
        {
          eyebrow: "Customers and companies",
          title: "Know who works where.",
          body: "Keep people and the organisations they belong to, with each person’s role, and the relationships between people. Duplicates are suggested and merged in one step.",
          bullets: ["Organisations with people and their roles", "Relationships between people, read from either side", "Duplicates found by email, phone and name"],
          link: "See contacts",
          mock: {
            title: "Maple Street Studio",
            rows: [
              { label: "Avery Chen", value: "Office manager" },
              { label: "Sam Okafor", value: "Founder" },
              { label: "Possible duplicate", value: "A. Chen", chip: "Merge" },
            ],
          },
        },
        {
          eyebrow: "Follow-ups",
          title: "Every promise becomes a task.",
          body: "Log calls, meetings and emails on a customer’s timeline, and turn what you promised into a task with an owner and a due day. Today shows what is overdue.",
          bullets: ["Calls, meetings, visits and notes on one timeline", "Tasks with an assignee and a due day", "Overdue and due-today on your Today page"],
          link: "See tasks",
          mock: {
            title: "Due today",
            rows: [
              { label: "Send a quote · Avery Chen", value: "Noah", chip: "Today" },
              { label: "Call back · Riverside Clinic", value: "Leah", chip: "Overdue" },
            ],
          },
        },
        {
          eyebrow: "Connect your tools",
          title: "Writ talks to the rest of your stack.",
          body: "Make API keys for your own scripts and send signed webhooks when people, consent, signups or cases change. Each key acts for its maker, in your workspace only.",
          bullets: ["API keys with the role you choose", "Signed webhooks to up to 10 endpoints", "A public API reference"],
          link: "See the features",
          mock: {
            title: "Webhooks",
            rows: [
              { label: "person.created", value: "Delivered", chip: "200" },
              { label: "consent.changed", value: "Delivered", chip: "200" },
              { label: "signup.confirmed", value: "Retrying" },
            ],
          },
        },
      ],
      marquee: {
        eyebrow: "Every channel",
        title: "Wherever customers reach you.",
        body: "Signup forms on your website, email, and the Facebook and Instagram inbox all land on the same customer record, with consent for each channel.",
        rows: [
          ["Website form", "Instagram", "Facebook", "Email", "Phone call", "Walk-in"],
          ["Formulaire web", "Instagram", "Facebook", "Courriel", "Appel", "Visite en personne"],
        ],
      },
      jobs: {
        eyebrow: "Made for a business",
        title: "The customer work that keeps a business going.",
        cards: [
          { title: "Organisations", desc: "Companies, the people in them and their roles." },
          { title: "Social inbox", desc: "Facebook and Instagram messages, shared by the team." },
          { title: "Tasks", desc: "Follow-ups with an owner and a due day." },
          { title: "Email", desc: "Newsletters and automatic welcome messages." },
          { title: "Events", desc: "Launches and open houses with places and reminders." },
          { title: "API and webhooks", desc: "Keys for your scripts, signed events for your tools." },
        ],
      },
      faq: [
        { q: "Does Writ have sales pipelines or invoices?", a: "Not yet. Writ is for customers, conversations and follow-ups today; pipelines and invoices are not built." },
        { q: "Can our whole team answer Instagram messages?", a: "Yes. Connect your Facebook Page and Instagram account, and owners, admins and staff answer from one inbox." },
        { q: "Can we connect Writ to our other tools?", a: "Yes. Owners and admins make API keys and add webhook endpoints in Settings." },
        { q: "Can we import our customers?", a: "Yes. Import a CSV file of up to 10,000 rows, check it and preview it, then commit or undo." },
        { q: "Where is our data kept?", a: "In Canada, on Amazon Web Services in Montréal (ca-central-1). We never sell it or share it." },
      ],
      closing: { title: "Give your customers a team that remembers.", sub: "Bring in your customers, connect your inbox, and start following up today." },
    },
    fr: {
      badge: "Entreprises",
      title: "Chaque client et chaque conversation, suivis.",
      sub: "Writ réunit vos clients, les entreprises pour lesquelles ils travaillent et chaque message au même endroit, pour que rien de ce que votre équipe a promis ne soit oublié.",
      stats: [["1", "Historique par client : appels, courriels et messages."], ...sharedStatsFr],
      features: [
        {
          eyebrow: "Clients et entreprises",
          title: "Sachez qui travaille où.",
          body: "Conservez les personnes et les organisations dont elles font partie, avec le rôle de chacune, et les liens entre les personnes. Les doublons sont suggérés et fusionnés en une étape.",
          bullets: ["Organisations avec leurs personnes et leurs rôles", "Liens entre personnes, lisibles des deux côtés", "Doublons repérés par courriel, téléphone et nom"],
          link: "Voir les contacts",
          mock: {
            title: "Studio de la rue Maple",
            rows: [
              { label: "Avery Chen", value: "Gestionnaire de bureau" },
              { label: "Sam Okafor", value: "Fondateur" },
              { label: "Doublon possible", value: "A. Chen", chip: "Fusionner" },
            ],
          },
        },
        {
          eyebrow: "Suivis",
          title: "Chaque promesse devient une tâche.",
          body: "Inscrivez appels, rencontres et courriels dans l’historique d’un client, et transformez ce que vous avez promis en tâche avec un responsable et une échéance. Aujourd’hui montre ce qui est en retard.",
          bullets: ["Appels, rencontres, visites et notes dans un seul historique", "Tâches avec un responsable et une échéance", "En retard et à faire aujourd’hui sur votre page Aujourd’hui"],
          link: "Voir les tâches",
          mock: {
            title: "À faire aujourd’hui",
            rows: [
              { label: "Envoyer une soumission · Avery Chen", value: "Noah", chip: "Aujourd’hui" },
              { label: "Rappeler · Clinique Riverside", value: "Leah", chip: "En retard" },
            ],
          },
        },
        {
          eyebrow: "Reliez vos outils",
          title: "Writ parle au reste de vos outils.",
          body: "Créez des clés d’API pour vos propres scripts et envoyez des webhooks signés quand des personnes, des consentements, des inscriptions ou des dossiers changent. Chaque clé agit au nom de son créateur, dans votre espace seulement.",
          bullets: ["Clés d’API avec le rôle de votre choix", "Webhooks signés vers jusqu’à 10 adresses", "Une référence d’API publique"],
          link: "Voir les fonctionnalités",
          mock: {
            title: "Webhooks",
            rows: [
              { label: "person.created", value: "Livré", chip: "200" },
              { label: "consent.changed", value: "Livré", chip: "200" },
              { label: "signup.confirmed", value: "Nouvel essai" },
            ],
          },
        },
      ],
      marquee: {
        eyebrow: "Tous les canaux",
        title: "Partout où vos clients vous joignent.",
        body: "Les formulaires de votre site, le courriel et la boîte de réception Facebook et Instagram aboutissent tous à la même fiche client, avec le consentement pour chaque canal.",
        rows: [
          ["Formulaire web", "Instagram", "Facebook", "Courriel", "Appel", "Visite en personne"],
          ["Website form", "Instagram", "Facebook", "Email", "Phone call", "Walk-in"],
        ],
      },
      jobs: {
        eyebrow: "Conçu pour une entreprise",
        title: "Le travail auprès des clients qui fait vivre une entreprise.",
        cards: [
          { title: "Organisations", desc: "Les entreprises, leurs personnes et leurs rôles." },
          { title: "Boîte sociale", desc: "Les messages Facebook et Instagram, partagés par l’équipe." },
          { title: "Tâches", desc: "Des suivis avec un responsable et une échéance." },
          { title: "Courriel", desc: "Infolettres et messages de bienvenue automatiques." },
          { title: "Événements", desc: "Lancements et portes ouvertes avec places et rappels." },
          { title: "API et webhooks", desc: "Des clés pour vos scripts, des événements signés pour vos outils." },
        ],
      },
      faq: [
        { q: "Writ offre-t-il des pipelines de vente ou des factures?", a: "Pas encore. Writ sert aujourd’hui aux clients, aux conversations et aux suivis; les pipelines et les factures ne sont pas construits." },
        { q: "Toute notre équipe peut-elle répondre aux messages Instagram?", a: "Oui. Reliez votre page Facebook et votre compte Instagram, et propriétaires, administrateurs et personnel répondent depuis une seule boîte." },
        { q: "Pouvons-nous relier Writ à nos autres outils?", a: "Oui. Les propriétaires et administrateurs créent des clés d’API et ajoutent des adresses de webhook dans les Paramètres." },
        { q: "Pouvons-nous importer nos clients?", a: "Oui. Importez un fichier CSV d’au plus 10 000 lignes, vérifiez-le et prévisualisez-le, puis confirmez ou annulez." },
        { q: "Où nos données sont-elles conservées?", a: "Au Canada, chez Amazon Web Services à Montréal (ca-central-1). Nous ne les vendons ni ne les partageons jamais." },
      ],
      closing: { title: "Donnez à vos clients une équipe qui se souvient.", sub: "Importez vos clients, reliez votre boîte de réception et commencez vos suivis dès aujourd’hui." },
    },
  },
};
