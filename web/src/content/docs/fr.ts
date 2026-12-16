import type { Doc, DocSlug } from "./nav";

// La documentation en français. Nommez les boutons et les pages comme
// l'application (messages/fr.json).

export const fr: Record<DocSlug, Doc> = {
  quickstart: {
    title: "Démarrage rapide",
    description: "De votre invitation à votre première liste de personnes.",
    body: `
À la fin de ce guide, vous serez connecté, vos contacts seront dans Writ et votre équipe sera en route.
> **Writ est en développement** Les espaces de travail sont ouverts avec chaque organisation à son arrivée. Pas encore sur Writ? [Créez un compte](/signup).
## Avant de commencer
- L’invitation que Writ a envoyée à votre adresse courriel.
- Un téléphone, ou un appareil qui prend en charge les clés d’accès, pour la deuxième étape de connexion.
- Un tableur de vos contacts, si vous en avez un, enregistré au format CSV.
## Configurer Writ
1. **Connectez-vous** Ouvrez le lien de votre invitation. Créez votre compte avec la même adresse courriel et choisissez une deuxième étape. Voir [Se connecter](/docs/sign-in).
2. **Faites le tour** La Vue d’ensemble montre ce qu’il y a à faire aujourd’hui. Les nouveaux espaces y trouvent aussi une liste pour bien démarrer.
3. **Ajoutez vos contacts** Ajoutez une personne dans Contacts, ou [importez un tableur](/docs/import).
4. **Invitez votre équipe** Dans Paramètres, sous Équipe, invitez des gens et choisissez ce que chacun peut faire. Voir [Inviter votre équipe](/docs/team).
## Et ensuite
- Regroupez les gens avec [des listes et des étiquettes](/docs/lists).
- Ouvrez votre premier dossier dans [Dossiers](/docs/casework).
- Écrivez à vos sympathisants : [Envoyer un courriel](/docs/email).
`,
  },
  workspace: {
    title: "Votre espace de travail",
    description: "Un espace privé pour votre organisation, et comment l’adapter.",
    body: `
Tout ce que votre organisation conserve dans Writ se trouve dans son espace de travail. Aucune autre organisation ne peut le voir.
## Types d’espaces
Chaque espace a un type, choisi à sa création. Le type détermine ses fonctions et ne peut plus changer ensuite.
| Type | Offre aussi |
| Bureau de circonscription | Les fonctions communes à tous |
| Campagne | Pétitions |
| Groupe de défense d’intérêts | Pétitions, adhésions, quarts de bénévolat, paiements |
| Organisme de bienfaisance | Pétitions, adhésions, quarts de bénévolat, paiements |
| Entreprise | Paiements |
> **Bureau et campagne ne se mélangent jamais** Un espace de campagne refuse les fichiers exportés d’un bureau.
## Adaptez-le
Dans Paramètres, les propriétaires et les administrateurs peuvent :
- Régler le **fuseau horaire**. Il détermine quand commence la journée et quand partent les courriels programmés.
- Choisir les **sections du menu** à afficher. En masquer une ne fait qu’alléger le menu.
- Ajouter des **champs personnalisés**, pour noter ce qui compte pour vous sur une personne.
- Renommer les **étiquettes** et les **sujets de dossiers**.
## Plusieurs espaces
Si vous en avez plusieurs, passez de l’un à l’autre par le menu des espaces, en haut de l’écran.
`,
  },
  team: {
    title: "Inviter votre équipe",
    description: "Ajoutez des gens et choisissez ce que chacun peut faire.",
    body: `
Les propriétaires et les administrateurs invitent les gens. Chacun arrive avec l’un de quatre rôles.
## Les rôles
| Rôle | Peut |
| Propriétaire | Tout, y compris la facturation et le journal d’activité |
| Administrateur | Gérer l’équipe, les paramètres et les données; envoyer des courriels; importer et exporter |
| Personnel | Travailler avec les personnes, les dossiers et les messages; rédiger des courriels et des publications à approuver |
| Bénévole | Voir seulement les listes qu’on lui confie |
## Envoyer une invitation
1. **Ouvrez Paramètres** Allez à Équipe.
2. **Invitez quelqu’un** Entrez son adresse courriel et choisissez un rôle.
3. **La personne accepte** Elle se connecte avec cette même adresse. Le lien sert une seule fois, et il expire.
## Changer un rôle ou retirer quelqu’un
Faites-le sur la même page. Le changement est immédiat, et les listes et les tâches de la personne se libèrent pour quelqu’un d’autre.
> **Il y a toujours un propriétaire** Le dernier ne peut ni partir ni être retiré. Nommez d’abord quelqu’un d’autre.
`,
  },
  import: {
    title: "Importer vos contacts",
    description: "Ajoutez un tableur. Vérifiez-le d’abord, annulez-le ensuite au besoin.",
    body: `
Les propriétaires et les administrateurs peuvent importer un fichier CSV d’au plus 10 000 lignes et 5 Mo. Excel, Google Sheets et Numbers peuvent tous en produire un.
## Importer un fichier
1. **Choisissez le fichier** Dans Contacts, sélectionnez Importer.
2. **Associez les colonnes** Indiquez à Writ la colonne du nom, du courriel, du téléphone, et ainsi de suite.
3. **Vérifiez l’aperçu** Writ montre ce qu’il ajoutera et les lignes qu’il ne peut pas lire. Rien n’est encore enregistré.
4. **Importez** Toutes les lignes entrent ensemble, ou aucune.
## Annuler une importation
Rouvrez l’importation et annulez-la. Les personnes ajoutées sont retirées.
## Les lignes ignorées
- Celles qui contiennent une valeur illisible, comme une adresse courriel sans @.
- Les personnes qui ont demandé à être effacées. Une importation ne peut pas les ramener.
>! **Cherchez ensuite les doublons** Writ propose, sur la fiche de chacun, les personnes qui se ressemblent. Voir [Personnes et ménages](/docs/contacts).
`,
  },
  contacts: {
    title: "Personnes et ménages",
    description: "Tous les gens que vous connaissez, et leurs liens.",
    body: `
Contacts contient une fiche par personne, avec tout ce que votre équipe sait d’elle.
## Trouver quelqu’un
Cherchez par nom, courriel ou téléphone, ou filtrez par étiquette et par langue.
## Ce que contient une fiche
- Le nom, la langue préférée et jusqu’à cinq courriels et cinq numéros de téléphone.
- L’adresse. Les personnes à la même adresse forment un **ménage**.
- Les [étiquettes](/docs/lists) et vos champs personnalisés.
- Le [consentement](/docs/consent), les dossiers, les conversations et une chronologie des événements.
## Organismes et relations
Associez une personne aux organismes dont elle fait partie, avec son rôle. Associez aussi les personnes entre elles, comme des conjoints ou des collègues.
## Fusionner des doublons
1. **Ouvrez la fiche** Writ propose celles qui semblent désigner la même personne.
2. **Comparez** Choisissez la fiche à conserver.
3. **Fusionnez** Les coordonnées, le consentement et les dossiers de l’autre la rejoignent. Une fusion ne peut pas être annulée.
## Supprimer quelqu’un
La suppression peut être annulée sur-le-champ. Pour effacer une personne définitivement à sa demande, voir [Confidentialité et vos données](/docs/privacy-data).
`,
  },
  lists: {
    title: "Listes et étiquettes",
    description: "Regroupez les gens, et laissez les groupes se tenir à jour.",
    body: `
Une **étiquette** est un mot que vous attachez à une personne. Une **liste** est une recherche enregistrée qui se met à jour toute seule.
## Créer une liste
1. **Ouvrez les listes** Dans Contacts, sélectionnez Toutes les listes, puis Créer une liste.
2. **Choisissez qui en fait partie** Par étiquette, langue, consentement, ville, code postal, champ personnalisé, ou selon qu’il y a un courriel ou un téléphone.
3. **Nommez-la** Les gens y entrent et en sortent d’eux-mêmes quand leur fiche change.
## Utiliser une liste
- Envoyez-lui [un courriel](/docs/email).
- Exportez-la, si vous êtes propriétaire ou administrateur.
- Confiez-la à un ou une bénévole, qui ne verra que ces personnes.
## Faire le ménage des étiquettes
Les propriétaires et les administrateurs les renomment ou les suppriment dans Paramètres, sous Étiquettes.
`,
  },
  consent: {
    title: "Consentement",
    description: "Sachez qui a dit oui, à quoi et quand.",
    body: `
Writ conserve le consentement de chaque personne pour chaque moyen : courriel, texto, téléphone et poste. Rien n’est jamais écrasé : vous pouvez toujours montrer d’où vient un oui.
## Consigner un changement
1. **Ouvrez la fiche** Trouvez Consentement sur la page de la personne.
2. **Consignez un changement** Choisissez le moyen, sa réponse, de quelle façon et quand.
3. **Ajoutez une remarque** Facultatif, comme « à l’assemblée publique ».
## Ce que Writ consigne pour vous
- Un oui, quand quelqu’un confirme un [formulaire d’inscription](/docs/signup-forms).
- Un non, quand quelqu’un se désabonne d’un courriel.
## Qui reçoit vos courriels
Un courriel ne va qu’aux personnes qui ont accepté, sauf si un propriétaire ou un administrateur en décide autrement pour cet envoi. Celles qui ont refusé n’en reçoivent jamais.
> **Votre responsabilité** Writ vous aide à tenir les registres qu’exige la Loi canadienne anti-pourriel. Il ne donne pas de conseils juridiques.
`,
  },
  tasks: {
    title: "Tâches et activités",
    description: "Ce qu’il reste à faire, et ce qui a été fait.",
    body: `
## Les tâches
Une tâche a un titre, une personne responsable et une échéance. Celles de l’équipe sont dans Tâches, et celles d’une personne sur sa fiche. Vos tâches en retard ou du jour s’affichent dans la Vue d’ensemble.
1. **Ajoutez une tâche** Dites ce qu’il faut faire.
2. **Choisissez pour qui** Elle est à vous, sauf si vous choisissez quelqu’un d’autre.
3. **Marquez-la comme terminée** Writ retient qui l’a faite, et quand.
## Les activités
Notez un appel, une rencontre, une visite, un courriel, une lettre ou une remarque sur la fiche d’une personne, en une ligne.
## La chronologie
La chronologie d’une personne réunit les activités, les dossiers, les courriels envoyés, le consentement et les conversations, du plus récent au plus ancien. Chaque collègue ne voit que ce que son rôle permet.
`,
  },
  casework: {
    title: "Dossiers",
    description: "Suivez une demande, du premier appel à la réponse.",
    body: `
Un dossier est la demande d’aide d’une personne. Il a un numéro, un sujet, un responsable et un historique.
## Ouvrir un dossier
1. **Partez de la personne** Ouvrez un dossier à partir de sa fiche, ou de Dossiers.
2. **Décrivez-le** Ajoutez un sujet, l’organisme concerné et une échéance s’il y en a une.
3. **Attribuez-le** Choisissez qui s’en occupe.
4. **Consignez le consentement à agir** Notez que la personne vous permet de parler en son nom.
## Le faire avancer
Un dossier est **ouvert**, **en attente** ou **fermé**. À surveiller montre ceux qui sont en retard ou sans nouvelles depuis 14 jours.
## Documents
Ajoutez des PDF et des photos d’au plus 5 Mo. Chaque fichier est analysé contre les logiciels malveillants avant de pouvoir être ouvert.
## Courriels dans un dossier
Transférez un courriel à l’adresse Writ de votre espace. Mettez le numéro dans l’objet, comme **[Dossier no 12]**, et il se classe tout seul. Sans numéro, il attend dans Courriels transférés.
`,
  },
  email: {
    title: "Envoyer un courriel",
    description: "Écrivez une fois, en français, en anglais ou les deux, et joignez les bonnes personnes.",
    body: `
Le personnel rédige les envois. Les propriétaires et les administrateurs les envoient.
## Avant le premier courriel
Dans Courriel, un propriétaire ou un administrateur règle l’expéditeur : le nom affiché, l’adresse de réponse et votre adresse postale. Chaque courriel la contient, avec un lien de désabonnement.
## Rédiger et envoyer
1. **Commencez un envoi** Dans Courriel, sélectionnez Nouvel envoi, ou partez d’un modèle.
2. **Rédigez-le** En français, en anglais ou les deux. Chacun reçoit la version qu’il préfère.
3. **Choisissez les destinataires** Tout le monde, ou l’une de vos [listes](/docs/lists). Writ indique combien de personnes cela représente.
4. **Envoyez-le, ou programmez-le** Tout de suite, ou au jour et à l’heure de votre choix.
## Mettre deux objets à l’essai
À partir de 1 000 personnes, Writ peut essayer deux objets auprès d’un petit groupe. Les autres reçoivent celui qui a le mieux réussi, ou celui que vous choisissez.
## Voir les résultats
La page d’un envoi montre combien de courriels sont arrivés, et combien non. Writ ne compte pas qui l’a ouvert.
`,
  },
  "automatic-messages": {
    title: "Messages automatiques",
    description: "Les courriels qui partent tout seuls.",
    body: `
Les messages automatiques sont désactivés jusqu’à ce qu’un propriétaire ou un administrateur les active, dans Courriel.
## Ce que Writ peut envoyer
| Message | Quand |
| Bienvenue | Quelqu’un confirme l’un de vos formulaires |
| Anniversaire | À une date conservée dans un champ personnalisé |
| Dossier sans nouvelles | À la personne responsable, après 14 jours de silence |
| Fin d’adhésion | 30 jours avant le dernier jour, et ce jour-là |
Les adhésions sont offertes aux groupes de défense d’intérêts et aux organismes de bienfaisance.
## Les bonnes manières, d’office
- Seules les personnes qui ont accepté reçoivent un mot de bienvenue, d’anniversaire ou d’adhésion.
- Chacun n’est envoyé qu’une fois par occasion.
- Ils partent entre 9 h et 20 h, dans votre fuseau horaire.
- Chacun contient un lien de désabonnement.
`,
  },
  "signup-forms": {
    title: "Formulaires d’inscription",
    description: "Une page où les gens demandent de vos nouvelles.",
    body: `
Chaque formulaire a sa page en français et en anglais. Vous pouvez aussi le placer sur votre site.
## Créer un formulaire
1. **Créez-le** Dans Formulaires d’inscription, sélectionnez Nouveau formulaire.
2. **Rédigez la page** Ajoutez un titre, une introduction, une image et un mot de remerciement.
3. **Choisissez des étiquettes** Toutes les personnes inscrites les reçoivent.
4. **Ouvrez-le** Partagez le lien, ou copiez le code pour votre site.
## Quand quelqu’un s’inscrit
Writ lui envoie un lien par courriel. Une fois le lien ouvert et confirmé, la personne est ajoutée à Contacts et son consentement est consigné. Si elle y était déjà, sa fiche ne change pas.
>! **Pourquoi confirmer?** Cela écarte les fautes de frappe et les adresses d’autrui, et vous laisse une preuve claire du consentement.
`,
  },
  inbox: {
    title: "Messagerie sociale",
    description: "Les messages et commentaires Facebook et Instagram au même endroit.",
    body: `
## Connecter un compte
1. **Ouvrez la Messagerie** Sélectionnez Comptes connectés. Il faut être propriétaire ou administrateur.
2. **Connectez-vous à Facebook** Choisissez les pages et les comptes Instagram à relier.
3. **Attendez un message** Les nouveaux messages et commentaires arrivent d’eux-mêmes.
## Répondre aux gens
Facebook et Instagram permettent de répondre à un message privé pendant 24 heures après le dernier message de la personne. Associez la conversation à une personne pour qu’elle rejoigne sa chronologie.
## Réponses automatiques
Dans Réponses automatiques, les propriétaires et les administrateurs règlent une réponse immédiate au premier message, et un message d’absence hors de vos heures d’ouverture. Une conversation en reçoit au plus une par jour et reste non lue pour votre équipe.
## Si un compte ne répond plus
Writ vous avise quand un compte doit être reconnecté, souvent après un changement de mot de passe. Reconnectez-le comme la première fois.
`,
  },
  posts: {
    title: "Publications",
    description: "Rédigez, faites approuver, et laissez partir à l’heure.",
    body: `
## Rédiger une publication
1. **Commencez** Dans Publications, sélectionnez Rédiger une publication.
2. **Choisissez le compte** Une page Facebook ou un compte Instagram que vous avez connecté.
3. **Ajoutez des images** Jusqu’à dix, chacune décrite pour les personnes qui ne peuvent pas la voir. Instagram en demande au moins une.
4. **Choisissez l’heure et soumettez** Elle attend d’être approuvée.
## Approuver une publication
Un propriétaire ou un administrateur l’approuve, ou la renvoie avec une remarque. Toute modification ensuite demande une nouvelle approbation.
> **Localisation retirée** Writ retire le lieu de chaque image avant de la conserver.
`,
  },
  volunteers: {
    title: "Bénévoles et quarts",
    description: "Donnez aux bénévoles ce qu’il leur faut, et planifiez qui vient quand.",
    body: `
## Les bénévoles de votre équipe
Invitez un ou une bénévole à partir de Bénévoles, puis attribuez-lui une liste. Cette personne voit les gens de la liste, et rien d’autre.
## Les quarts
Les quarts sont offerts aux groupes de défense d’intérêts et aux organismes de bienfaisance.
1. **Ajoutez un quart** Dans Quarts, indiquez le titre, le lieu, les heures et le nombre de personnes voulu.
2. **Rendez-le public** Partagez sa page : les gens s’y inscrivent et confirment par courriel.
3. **Ou inscrivez des gens** Ajoutez n’importe qui de vos contacts.
4. **Notez qui est venu** Les heures s’ajoutent toutes seules.
## Compétences et heures
Conservez les compétences et les disponibilités de chacun sur sa fiche. Vous pouvez aussi y noter les heures données hors d’un quart.
`,
  },
  memberships: {
    title: "Adhésions",
    description: "Membres, durées et renouvellements, pour les groupes de défense d’intérêts et les organismes de bienfaisance.",
    body: `
## Préparez vos types
Un propriétaire ou un administrateur crée un type pour chaque sorte d’adhésion : sa durée, de 1 à 24 mois ou à vie, et son prix s’il y en a un.
## Ajouter un membre
1. **Ajoutez une adhésion** À partir d’Adhésions, ou de la fiche de la personne.
2. **Choisissez le type** Et le premier jour.
3. **Consignez le paiement** À la main, ou par [un lien de paiement](/docs/payments). L’adhésion commence une fois payée.
## Renouvellements
La Vue d’ensemble compte les adhésions qui achèvent et celles qui sont échues. Activez le rappel dans les [messages automatiques](/docs/automatic-messages) pour prévenir vos membres avant la fin.
`,
  },
  petitions: {
    title: "Pétitions",
    description: "Recueillez des signatures fiables.",
    body: `
Les pétitions sont offertes aux campagnes, aux groupes de défense d’intérêts et aux organismes de bienfaisance.
## Lancer une pétition
1. **Rédigez-la** Dans Pétitions, sélectionnez Nouvelle pétition. Dites ce que vous demandez et à qui, en français, en anglais ou les deux.
2. **Choisissez ce qu’elle demande** L’objectif, le code postal et le commentaire sont facultatifs.
3. **Ouvrez-la** Un propriétaire ou un administrateur l’ouvre. Partagez sa page, ou placez-la sur votre site.
> **Le texte est fixé** Dès la première signature, les mots ne changent plus : les gens ont toujours signé ce que vous montrez.
## Comment on signe
Chaque personne confirme par courriel avant que sa signature compte. Elle rejoint vos contacts, mais n’aura de vos nouvelles que si elle a coché la case pour en recevoir.
## La remettre
Imprimez la feuille de signatures. Writ note dans le journal d’activité qui l’a imprimée.
`,
  },
  payments: {
    title: "Paiements",
    description: "Demandez un paiement par un lien, au moyen de votre propre compte Helcim.",
    body: `
Les paiements sont offerts aux groupes de défense d’intérêts, aux organismes de bienfaisance et aux entreprises. L’argent va directement dans votre compte Helcim, et Writ ne voit jamais les numéros de carte.
## Connecter Helcim
Un propriétaire crée un jeton d’API dans Helcim et le colle dans Paramètres, sous Paiements. Les étapes sont sur cette page.
## Demander un paiement
1. **Créez un lien** Dans Paiements, indiquez le montant, l’objet, et si on paie une fois ou chaque mois.
2. **Choisissez la personne** Facultatif. Le paiement est alors associé à sa fiche.
3. **Envoyez le lien** Il fonctionne pendant 24 heures. On paie par carte, sur une page dans sa langue.
## Paiements mensuels
Un lien mensuel prélève le premier mois sur la page. Helcim conserve la carte et prélève le même montant chaque mois par la suite, et chaque mois s’affiche dans Paiements. Le lien d’une adhésion d’un mois est mensuel, et chaque paiement ajoute un mois.
Pour les arrêter, choisissez Arrêter les paiements mensuels à côté du paiement, ou annulez l’adhésion qu’ils paient. Les personnes qui veulent arrêter communiquent avec vous. Les paiements mensuels annulés dans Helcim s’arrêtent aussi dans Writ.
## Remboursements
Les remboursements se font dans votre compte Helcim. Writ ne les affiche pas encore.
> **Ce n’est pas un reçu fiscal** Writ ne délivre pas de reçus officiels de dons.
`,
  },
  "sign-in": {
    title: "Se connecter",
    description: "Votre mot de passe, votre deuxième étape, et quoi faire si vous les perdez.",
    body: `
Tout le monde se connecte en deux étapes, ou avec une clé d’accès.
## Choisir une deuxième étape
| Méthode | Ce que c’est |
| Clé d’accès | Votre empreinte, votre visage ou le NIP de votre appareil. Elle remplace aussi le mot de passe |
| Application d’authentification | Un code à six chiffres dans une application de votre téléphone |
| Clé de sécurité | Une petite clé à brancher ou à toucher |
## Gérer votre connexion
Dans Paramètres, ouvrez Votre connexion pour ajouter ou retirer des méthodes. Writ vérifie d’abord qui vous êtes. La dernière ne peut pas être retirée.
>! **Ajoutez une autre méthode** Si vous perdez votre téléphone, vous pourrez quand même entrer.
## Mot de passe oublié
1. **Sélectionnez Mot de passe oublié** Sur la page de connexion.
2. **Consultez vos courriels** Ouvrez le lien envoyé par Writ.
3. **Choisissez un nouveau mot de passe** Puis connectez-vous, avec votre deuxième étape.
## Compte verrouillé
Cinq mauvais mots de passe ou codes verrouillent le compte. [Écrivez-nous](/contact) pour le déverrouiller.
`,
  },
  "privacy-data": {
    title: "Confidentialité et vos données",
    description: "Où sont vos données, qui les voit, et comment répondre à une demande.",
    body: `
## Où elles se trouvent
Writ est conçu pour conserver vos données au Canada. Celles de chaque organisation sont séparées de toutes les autres dans la base de données même. Consultez notre [politique de confidentialité](/privacy).
## Quand quelqu’un demande ce que vous détenez
1. **Ouvrez la fiche** Dans Contacts.
2. **Créez un rapport d’accès** Un propriétaire ou un administrateur réunit tout sur une page.
3. **Imprimez-le ou enregistrez-le** Writ note qu’il a été créé.
## Quand quelqu’un demande à être effacé
Supprimez la personne, puis [écrivez-nous](/contact) pour l’effacer définitivement. Une importation ultérieure ne peut pas la ramener.
## Exportations
Les propriétaires et les administrateurs peuvent exporter les personnes en fichier CSV. Seule la personne qui l’a demandé peut le télécharger, pendant 24 heures.
## Le journal d’activité
Les propriétaires y voient qui a fait quoi, et quand, dans Paramètres. Personne ne peut le modifier ni en supprimer.
`,
  },
  troubleshooting: {
    title: "Dépannage",
    description: "Des solutions aux problèmes les plus courants.",
    body: `
## Je ne vois pas une section
Votre rôle ne la comprend peut-être pas, votre type d’espace non plus, ou elle est masquée. Un propriétaire ou un administrateur peut vérifier dans Paramètres, sous Sections du menu.
## Mon invitation ne fonctionne pas
Elle a peut-être expiré ou déjà servi, ou vous êtes connecté avec une autre adresse. Demandez-en une nouvelle.
## Quelqu’un n’a pas reçu mon courriel
- La personne a peut-être refusé, ou n’a jamais accepté. Vérifiez le [consentement](/docs/consent) sur sa fiche.
- Son adresse a peut-être rejeté un courriel, ou la personne l’a signalé comme indésirable.
- Elle a peut-être plusieurs adresses. Writ écrit à la principale.
## Je ne peux pas répondre à un message
Facebook et Instagram ne permettent une réponse privée que pendant 24 heures après le dernier message de la personne.
## Mon importation a ignoré des lignes
L’aperçu dit pourquoi pour chaque ligne. Voir [Importer vos contacts](/docs/import).
## Toujours bloqué?
[Écrivez-nous](/contact) en indiquant la page où vous étiez et la référence affichée avec l’erreur.
`,
  },
};
