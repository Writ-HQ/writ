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
    date: "2026-12-16",
    tags: ["platform"],
    en: {
      title: "Payments through Helcim",
      items: [
        "Payments now go through Helcim, a Canadian payment company. Connect your own Helcim account in Settings, and money goes straight to it.",
        "Payment links can be for a single payment or monthly. A monthly link takes the first month now and the rest each month, and your team can stop it at any time.",
        "A membership paid monthly stops its payments when it is cancelled.",
        "Paying for Writ itself also goes through Helcim, with the card typed into Helcim’s secure form.",
      ],
    },
    fr: {
      title: "Les paiements par Helcim",
      items: [
        "Les paiements passent maintenant par Helcim, une entreprise de paiement canadienne. Connectez votre propre compte Helcim dans les Paramètres, et l’argent y va directement.",
        "Les liens de paiement peuvent être pour un seul paiement ou mensuels. Un lien mensuel prélève le premier mois tout de suite et les autres chaque mois, et votre équipe peut l’arrêter en tout temps.",
        "Une adhésion payée chaque mois cesse ses paiements quand elle est annulée.",
        "Le paiement de Writ lui-même passe aussi par Helcim, la carte étant saisie dans le formulaire sécurisé de Helcim.",
      ],
    },
  },
  {
    date: "2026-12-14",
    tags: ["people", "platform", "website"],
    en: {
      title: "A welcome tour, Integrations and Home",
      items: [
        "A short welcome tour for each new person in a workspace. It points to the parts of the sidebar their role can use, and opens only once.",
        "Integrations: see what Writ connects to today, such as Facebook and Instagram, spreadsheets, signing in with Google or Microsoft, API keys and webhooks, and what is coming next.",
        "The Overview is now called Home.",
        "Contacts shows 20 people a page.",
        "Smoother scrolling in the app.",
        "On the website: a blog, a section on integrations, a See a demo button beside Sign up, and a new look for the security section and the pages for each kind of organisation.",
      ],
    },
    fr: {
      title: "Une visite guidée, les Intégrations et l’Accueil",
      items: [
        "Une courte visite guidée pour chaque nouvelle personne dans un espace de travail. Elle présente les parties de la barre latérale que son rôle permet d’utiliser, et ne s’ouvre qu’une fois.",
        "Intégrations : voyez à quoi Writ se connecte aujourd’hui, comme Facebook et Instagram, les feuilles de calcul, la connexion avec Google ou Microsoft, les clés d’API et les webhooks, et ce qui s’en vient.",
        "La Vue d’ensemble s’appelle maintenant Accueil.",
        "Contacts affiche 20 personnes par page.",
        "Un défilement plus fluide dans l’application.",
        "Sur le site Web : un blogue, une section sur les intégrations, un bouton Voir une démo à côté de S’inscrire, et un nouveau style pour la section sur la sécurité et les pages de chaque type d’organisation.",
      ],
    },
  },
  {
    date: "2026-12-13",
    tags: ["people", "platform", "website"],
    en: {
      title: "Book a demo, and easier reading",
      items: [
        "Easier reading in the app: larger text in a centred column.",
        "The map now shows town names, places and highway numbers, and its counts stay put as you zoom.",
        "Clearer pages when a link leads nowhere, on the website and in the app.",
        "On the website: book a demo straight into the team’s calendar, a page for each kind of organisation, and six of Writ’s real screens on the Features page.",
      ],
    },
    fr: {
      title: "Réservez une démo, et une lecture plus facile",
      items: [
        "Une lecture plus facile dans l’application : un texte plus grand dans une colonne centrée.",
        "La carte affiche maintenant les noms de villes, les lieux et les numéros de routes, et ses chiffres restent en place quand vous zoomez.",
        "Des pages plus claires quand un lien ne mène nulle part, sur le site Web et dans l’application.",
        "Sur le site Web : réservez une démo directement dans le calendrier de l’équipe, une page pour chaque type d’organisation, et six vrais écrans de Writ sur la page Fonctionnalités.",
      ],
    },
  },
  {
    date: "2026-12-12",
    tags: ["people", "privacy", "account", "website"],
    en: {
      title: "Events, riding maps and breach records",
      items: [
        "Events, for every kind of organisation: a page in English and French with a place or an online link, replies confirmed by email, a waitlist when places run out, a reminder before it starts, and check-in at the door.",
        "Riding maps: Writ finds each household’s riding from open data, without sending addresses anywhere. Choose your riding in Settings, see it on a person’s household card, filter lists by riding, and export it.",
        "A map of where your people and cases are, counted by area, with your riding drawn on it.",
        "Breach records: anyone on the team can report a possible privacy breach, and owners work through it step by step, from what happened to who to notify, with a register to keep.",
        "Your profile: change your name and email address, and choose a face from 118 illustrations.",
        "Creating an account now asks you to agree to the terms of service, the privacy policy and the acceptable use policy, and keeps a record of it.",
        "On the website: a cookie box that sends error reports from your browser only if you accept, new Features, Security, Docs and Changelog pages, and sign-up instead of the waiting list.",
      ],
    },
    fr: {
      title: "Événements, cartes des circonscriptions et registre des atteintes",
      items: [
        "Les événements, pour tous les types d’organisations : une page en français et en anglais avec un lieu ou un lien en ligne, des réponses confirmées par courriel, une liste d’attente quand les places sont prises, un rappel avant le début, et l’enregistrement à l’entrée.",
        "Cartes des circonscriptions : Writ trouve la circonscription de chaque ménage à partir de données ouvertes, sans envoyer d’adresse ailleurs. Choisissez votre circonscription dans les Paramètres, voyez-la sur la fiche du ménage d’une personne, filtrez les listes par circonscription et exportez-la.",
        "Une carte de l’endroit où se trouvent vos personnes et vos dossiers, comptés par secteur, avec votre circonscription tracée dessus.",
        "Registre des atteintes : toute l’équipe peut signaler une atteinte possible à la vie privée, et les propriétaires la traitent étape par étape, de ce qui s’est passé à qui aviser, avec un registre à tenir.",
        "Votre profil : changez votre nom et votre adresse courriel, et choisissez un visage parmi 118 illustrations.",
        "La création d’un compte demande maintenant d’accepter les conditions d’utilisation, la politique de confidentialité et la politique d’utilisation acceptable, et en garde une trace.",
        "Sur le site Web : une boîte de témoins qui n’envoie les rapports d’erreurs de votre navigateur que si vous acceptez, de nouvelles pages Fonctionnalités, Sécurité, Guide et Nouveautés, et l’inscription au lieu de la liste d’attente.",
      ],
    },
  },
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
        "Payment links for advocacy groups, charities and businesses.",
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
        "Des liens de paiement pour les groupes de défense d’intérêts, les organismes de bienfaisance et les entreprises.",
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
