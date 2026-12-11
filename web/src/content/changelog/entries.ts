import type { Locale } from "@/i18n/routing";

// What has changed in Writ, newest first, for /changelog. One entry a
// day at most: the date is the entry's anchor. Write for the people who
// use Writ, not the people who build it, and only about what is built.

export const TAGS = ["people", "casework", "email", "social", "volunteers", "petitions", "account", "privacy", "platform", "website"] as const;
export type Tag = (typeof TAGS)[number];

type Text = { title: string; items: string[] };
export type Entry = {
  /** YYYY-MM-DD. */
  date: string;
  tags: Tag[];
} & Record<Locale, Text>;

export const entries: Entry[] = [
  {
    date: "2026-12-11",
    tags: ["petitions", "account", "website"],
    en: {
      title: "Petitions, guided setup and a new sign-in",
      items: [
        "Petitions, for campaigns, advocacy groups and charities. Each has its own page in English and French, or sits on your website. A signature counts once the person confirms it by email.",
        "Signature sheets: print a petition’s signatures when you need them on paper.",
        "Guided setup: a few short questions, and your workspace starts with the sections, tags and templates that fit your organisation.",
        "New sign-in pages in both languages, with a passkey, an authenticator app or a security key. Manage yours in Settings, and reset a forgotten password by email.",
        "A button to show the password you are typing.",
        "Access reports now include a person’s activities, tasks and petition signatures.",
        "Opening a section of the app is faster.",
      ],
    },
    fr: {
      title: "Pétitions, configuration guidée et nouvelle connexion",
      items: [
        "Les pétitions, pour les campagnes, les groupes de défense d’intérêts et les organismes de bienfaisance. Chacune a sa page en français et en anglais, ou s’intègre à votre site. Une signature compte une fois confirmée par courriel.",
        "Feuilles de signatures : imprimez les signatures d’une pétition lorsqu’il vous les faut sur papier.",
        "Configuration guidée : quelques courtes questions, et votre espace de travail démarre avec les sections, les étiquettes et les modèles qui conviennent à votre organisation.",
        "De nouvelles pages de connexion dans les deux langues, avec une clé d’accès, une application d’authentification ou une clé de sécurité. Gérez les vôtres dans les Paramètres et réinitialisez un mot de passe oublié par courriel.",
        "Un bouton pour afficher le mot de passe que vous tapez.",
        "Les rapports d’accès comprennent maintenant les activités, les tâches et les signatures de pétitions d’une personne.",
        "Les sections de l’application s’ouvrent plus vite.",
      ],
    },
  },
  {
    date: "2026-12-10",
    tags: ["volunteers", "people", "email", "platform"],
    en: {
      title: "Volunteer shifts, memberships and tasks",
      items: [
        "Volunteer shifts for advocacy groups and charities: publish a shift, fill its places, and keep track of who came and the hours they gave.",
        "Memberships: types, terms and renewals, with a reminder before one ends.",
        "Tasks, with an owner and a due day. Yours show up on the Overview.",
        "A timeline on every person: calls, meetings, emails, cases and consent in one place.",
        "Organisations, and how the people in your contacts are related to them and to each other.",
        "Emails can be scheduled, carry a picture, and try two subject lines on a small group first.",
        "Automatic messages: a welcome, a birthday email, and a reminder about cases that have gone quiet.",
        "Payment links through your own Stripe account, for advocacy groups, charities and businesses.",
        "API keys and webhooks, to connect Writ to your other software.",
      ],
    },
    fr: {
      title: "Quarts de bénévolat, adhésions et tâches",
      items: [
        "Les quarts de bénévolat, pour les groupes de défense d’intérêts et les organismes de bienfaisance : publiez un quart, comblez les places, et suivez les présences et les heures données.",
        "Les adhésions : types, durées et renouvellements, avec un rappel avant la fin.",
        "Les tâches, avec une personne responsable et une échéance. Les vôtres s’affichent dans la Vue d’ensemble.",
        "Une chronologie pour chaque personne : appels, rencontres, courriels, dossiers et consentement au même endroit.",
        "Les organismes, et les liens qu’ont vos contacts avec eux et entre eux.",
        "Les courriels peuvent être programmés, contenir une image et mettre deux objets à l’essai auprès d’un petit groupe.",
        "Des messages automatiques : un mot de bienvenue, un courriel d’anniversaire et un rappel pour les dossiers sans nouvelles.",
        "Des liens de paiement par votre propre compte Stripe, pour les groupes de défense d’intérêts, les organismes de bienfaisance et les entreprises.",
        "Des clés d’API et des webhooks, pour relier Writ à vos autres logiciels.",
      ],
    },
  },
  {
    date: "2026-12-09",
    tags: ["platform", "privacy", "social", "email"],
    en: {
      title: "For every kind of organisation",
      items: [
        "Charities and businesses join constituency offices, campaigns and advocacy groups. Each kind gets the features that suit it.",
        "Access reports: everything held about a person on one page, to print or save when they ask for it.",
        "An activity log for owners: who did what, and when.",
        "Auto-replies on Facebook and Instagram, for a first message or outside office hours.",
        "Signup forms became landing pages, with a picture, an introduction and a version for your own website.",
        "Email templates: save the text you use often.",
        "A getting-started checklist for new workspaces.",
      ],
    },
    fr: {
      title: "Pour tous les types d’organisations",
      items: [
        "Les organismes de bienfaisance et les entreprises s’ajoutent aux bureaux de circonscription, aux campagnes et aux groupes de défense d’intérêts. Chaque type obtient les fonctions qui lui conviennent.",
        "Les rapports d’accès : tout ce qui est conservé sur une personne, sur une page à imprimer ou à enregistrer lorsqu’elle le demande.",
        "Un journal d’activité pour les propriétaires : qui a fait quoi, et quand.",
        "Des réponses automatiques sur Facebook et Instagram, au premier message ou hors des heures de bureau.",
        "Les formulaires d’inscription sont devenus des pages complètes, avec une image, une introduction et une version pour votre site.",
        "Des modèles de courriel : conservez les textes que vous utilisez souvent.",
        "Une liste de démarrage pour les nouveaux espaces de travail.",
      ],
    },
  },
  {
    date: "2026-12-06",
    tags: ["casework", "website"],
    en: {
      title: "Documents and email on cases",
      items: [
        "Add PDFs and photos to a case. Each is scanned for malware before anyone can open it.",
        "Forward an email to your office’s Writ address, with the case number in the subject, and it files itself.",
        "A new page about Writ.",
      ],
    },
    fr: {
      title: "Documents et courriels dans les dossiers",
      items: [
        "Ajoutez des PDF et des photos à un dossier. Chaque fichier est analysé contre les logiciels malveillants avant de pouvoir être ouvert.",
        "Transférez un courriel à l’adresse Writ de votre bureau, avec le numéro du dossier dans l’objet : il se classe tout seul.",
        "Une nouvelle page à propos de Writ.",
      ],
    },
  },
  {
    date: "2026-12-04",
    tags: ["social", "privacy", "account"],
    en: {
      title: "Comments, pictures and invitations",
      items: [
        "Comments on your Facebook and Instagram posts arrive in the inbox, beside your messages.",
        "Posts take pictures, each with a description for people who can’t see it. Location details are removed before a picture is kept.",
        "Invite teammates by email, in English and French.",
        "Once a person is erased, a later import can’t bring them back.",
      ],
    },
    fr: {
      title: "Commentaires, images et invitations",
      items: [
        "Les commentaires sur vos publications Facebook et Instagram arrivent dans la boîte de réception, avec vos messages.",
        "Les publications acceptent des images, chacune avec une description pour les personnes qui ne peuvent pas la voir. Les données de localisation sont retirées avant de conserver l’image.",
        "Invitez vos collègues par courriel, en français et en anglais.",
        "Une fois une personne effacée, une importation ultérieure ne peut pas la ramener.",
      ],
    },
  },
  {
    date: "2026-12-03",
    tags: ["people", "casework", "email", "social"],
    en: {
      title: "The app takes shape",
      items: [
        "Screens for contacts, casework, email, signup forms, volunteers, the inbox and posts.",
        "An overview with today’s tasks, the week’s cases and your next posts.",
        "Make and change lists in Contacts.",
        "See how many people an email will reach before you send it.",
        "A time zone for each workspace, so “today” means your today.",
      ],
    },
    fr: {
      title: "L’application prend forme",
      items: [
        "Des écrans pour les contacts, les dossiers, les courriels, les formulaires d’inscription, les bénévoles, la boîte de réception et les publications.",
        "Une vue d’ensemble avec les tâches du jour, les dossiers de la semaine et vos prochaines publications.",
        "Créez et modifiez des listes dans Contacts.",
        "Voyez combien de personnes un courriel rejoindra avant de l’envoyer.",
        "Un fuseau horaire par espace de travail, pour qu’« aujourd’hui » soit bien le vôtre.",
      ],
    },
  },
  {
    date: "2026-12-02",
    tags: ["email", "social", "privacy"],
    en: {
      title: "Email, signup forms and social",
      items: [
        "Email in English, French or both, with an unsubscribe link in every message.",
        "Signup forms that ask people to confirm by email before they join your list.",
        "One inbox for Facebook and Instagram messages, matched to your contacts.",
        "Facebook posts, written by your team and approved before they go out.",
        "Exports, for owners and admins only.",
      ],
    },
    fr: {
      title: "Courriels, formulaires et réseaux sociaux",
      items: [
        "Des courriels en français, en anglais ou dans les deux langues, avec un lien de désabonnement dans chaque message.",
        "Des formulaires d’inscription qui demandent une confirmation par courriel avant l’ajout à votre liste.",
        "Une seule boîte de réception pour les messages Facebook et Instagram, associés à vos contacts.",
        "Des publications Facebook rédigées par votre équipe et approuvées avant d’être publiées.",
        "Des exportations, réservées aux propriétaires et aux administrateurs.",
      ],
    },
  },
  {
    date: "2026-12-01",
    tags: ["people", "casework", "privacy"],
    en: {
      title: "Contacts, consent and casework",
      items: [
        "Contacts with households, tags and your own fields.",
        "Consent for email, texts, phone and mail, with its full history.",
        "Cases, from the first call to the answer, with notes, due dates and a reminder when one goes quiet.",
        "Lists that keep themselves up to date. Volunteers see only the lists you give them.",
        "Import a spreadsheet: check it first, and undo it after.",
        "Find duplicates and merge them.",
      ],
    },
    fr: {
      title: "Contacts, consentement et dossiers",
      items: [
        "Des contacts avec ménages, étiquettes et champs personnalisés.",
        "Le consentement pour les courriels, les textos, le téléphone et la poste, avec tout son historique.",
        "Des dossiers, du premier appel à la réponse, avec des notes, des échéances et un rappel lorsque l’un d’eux reste sans nouvelles.",
        "Des listes qui se tiennent à jour. Les bénévoles ne voient que celles que vous leur confiez.",
        "Importez un tableur : vérifiez-le d’abord, annulez-le au besoin.",
        "Trouvez les doublons et fusionnez-les.",
      ],
    },
  },
  {
    date: "2026-11-30",
    tags: ["account", "privacy"],
    en: {
      title: "Workspaces and teams",
      items: [
        "A workspace for each organisation, kept apart from every other in the database itself.",
        "Four roles: owner, admin, staff and volunteer.",
        "Everyone on the team signs in with a second step.",
      ],
    },
    fr: {
      title: "Espaces de travail et équipes",
      items: [
        "Un espace de travail par organisation, séparé de tous les autres dans la base de données même.",
        "Quatre rôles : propriétaire, administrateur, personnel et bénévole.",
        "Toute l’équipe se connecte avec une deuxième étape.",
      ],
    },
  },
  {
    date: "2026-11-24",
    tags: ["website"],
    en: {
      title: "The website opens",
      items: [
        "Writ’s website is ready, in English and French.",
        "Our manifesto, privacy policy and terms of service are published.",
      ],
    },
    fr: {
      title: "Le site Web est en ligne",
      items: [
        "Le site de Writ est prêt, en français et en anglais.",
        "Notre manifeste, notre politique de confidentialité et nos conditions d’utilisation sont publiés.",
      ],
    },
  },
];
