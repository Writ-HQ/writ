import type { LegalDoc, LegalSlug } from "./types";

// The legal pages in French. They must match en.ts section for section: the
// same pages, sections and block shapes in the same order, and the same
// {tokens} in the same blocks (checked by legal.test.ts).

export const fr: Record<LegalSlug, LegalDoc> = {
  privacy: {
    title: "Politique de confidentialité",
    description: "Comment Writ recueille, utilise, communique et protège les renseignements personnels.",
    intro: [
      "La présente politique explique comment {entity} (« Writ », « nous ») recueille, utilise, communique et protège les renseignements personnels lorsque vous visitez ce site Web ou communiquez avec nous, ainsi que ceux que nous détenons encore de notre liste d’attente.",
      "Nous traitons les renseignements personnels conformément à la Loi sur la protection des renseignements personnels et les documents électroniques (LPRPDE) du Canada et, lorsqu’elles s’appliquent à vous, aux lois provinciales sur la protection des renseignements personnels, comme la Loi sur la protection des renseignements personnels dans le secteur privé du Québec et les lois sur la protection des renseignements personnels de la Colombie-Britannique et de l’Alberta. Nos courriels respectent la Loi canadienne anti-pourriel (LCAP).",
    ],
    short: [
      "Sur ce site Web, nous recueillons seulement ce que vous nous envoyez, ainsi que les journaux techniques dont tout site Web a besoin.",
      "Nous nous en servons pour vous informer au sujet de Writ et de son lancement. Nous ne vendons pas ces renseignements, ne les utilisons pas à des fins publicitaires et ne nous en servons pas pour entraîner des modèles d’intelligence artificielle.",
      "Vous pouvez demander en tout temps à consulter, à corriger ou à supprimer vos renseignements en écrivant à {privacyEmail}.",
      "Le produit Writ est conçu pour conserver les données des campagnes au Canada. Les lieux d’hébergement de ce site Web et de la liste d’attente sont indiqués à la page Sous-traitants.",
    ],
    sections: [
      {
        title: "Ce que nous recueillons",
        body: [
          {
            list: [
              "Si vous vous êtes inscrit à la liste d’attente lorsqu’elle était ouverte : votre nom, votre adresse courriel, votre organisation si vous l’indiquez, le type d’organisation, votre province ou territoire, la langue que vous avez utilisée, ainsi que le libellé exact du consentement que vous avez donné, avec la date et l’heure.",
              "Lorsque vous nous écrivez : votre message et les coordonnées que vous y incluez.",
              "Lorsque vous visitez ce site Web : l’entreprise qui l’héberge, {siteHost}, enregistre des renseignements techniques comme votre adresse IP, votre navigateur et les pages demandées, afin de vous fournir le site et d’en assurer la sécurité.",
            ],
          },
          "Nous n’utilisons aucun outil d’analyse, de publicité ou de suivi des médias sociaux sur ce site Web. La Politique relative aux témoins décrit le seul témoin (cookie) que nous utilisons.",
        ],
      },
      {
        title: "Comment nous les utilisons",
        body: [
          {
            list: [
              "Pour vous envoyer des nouvelles au sujet de la liste d’attente et du lancement de Writ, si vous y avez consenti lors de votre inscription.",
              "Pour vous répondre lorsque vous nous écrivez.",
              "Pour planifier le projet pilote, par exemple en voyant quels types d’organisations et quelles provinces s’y intéressent.",
              "Pour assurer la sécurité et le bon fonctionnement de ce site Web.",
              "Pour respecter nos obligations légales.",
            ],
          },
          "Nous n’utilisons pas vos renseignements à d’autres fins sans d’abord vous le demander, sauf si la loi l’exige ou le permet.",
        ],
      },
      {
        title: "Consentement et courriel",
        body: [
          "Nous vous envoyons des nouvelles par courriel seulement si vous avez coché la case de consentement en vous inscrivant à la liste d’attente. Chaque courriel indique qui l’envoie et contient un lien de désabonnement. Vous pouvez retirer votre consentement en tout temps au moyen de ce lien ou en écrivant à {privacyEmail}; nous y donnons suite dans un délai de 10 jours ouvrables.",
        ],
      },
      {
        title: "Avec qui nous les communiquons",
        body: [
          "Nous communiquons des renseignements personnels uniquement aux entreprises qui exploitent ce site Web et conservent la liste d’attente pour nous, et seulement pour qu’elles puissent fournir ce service. Elles sont énumérées à la page Sous-traitants et sont tenues de protéger ces renseignements et de ne les utiliser à aucune autre fin.",
          "Nous pouvons communiquer des renseignements si la loi l’exige, par exemple en vertu d’une ordonnance d’un tribunal. Nous ne vendons jamais de renseignements personnels et ne les communiquons jamais à des partis politiques, à des campagnes ou à des annonceurs.",
        ],
      },
      {
        title: "Où ils sont conservés",
        body: [
          "La liste d’attente est conservée chez {waitlistHost}. Ce site Web est hébergé par {siteHost}. Si un fournisseur de services conserve ou traite des renseignements à l’extérieur du Canada, ceux-ci sont assujettis aux lois de ce pays, et les autorités de ce pays pourraient y avoir accès.",
          "Le produit Writ est conçu pour conserver les données des campagnes au Canada, dans la région Canada (Centre) d’Amazon Web Services.",
        ],
      },
      {
        title: "Durée de conservation",
        body: [
          "Nous conservons vos renseignements de la liste d’attente jusqu’à ce que vous nous demandiez de les supprimer, ou pendant 24 mois après le lancement de Writ si vous n’êtes pas devenu client, selon la première de ces éventualités. Les messages que vous nous envoyez sont conservés aussi longtemps que nous en avons besoin pour vous aider. Les journaux d’hébergement sont conservés pendant la période fixée par l’hébergeur.",
        ],
      },
      {
        title: "Comment nous les protégeons",
        body: [
          "Les renseignements circulent au moyen de connexions chiffrées (HTTPS). Seules les personnes de Writ qui en ont besoin peuvent les consulter, et l’accès à la base de données est restreint. Aucun système n’est parfaitement sûr; si une atteinte à la sécurité présente un risque réel de préjudice grave pour vous, nous vous en aviserons et la signalerons au Commissariat à la protection de la vie privée du Canada et, s’il y a lieu, à la Commission d’accès à l’information du Québec.",
        ],
      },
      {
        title: "Vos droits",
        body: [
          {
            list: [
              "Consulter les renseignements personnels que nous détenons à votre sujet.",
              "Les faire corriger s’ils sont inexacts.",
              "Retirer votre consentement et faire supprimer vos renseignements.",
              "Lorsque la loi du Québec s’applique, les recevoir dans un format technologique structuré et couramment utilisé.",
            ],
          },
          "Écrivez à {privacyEmail}. Nous répondons dans un délai de 30 jours. Si vous n’êtes pas satisfait, vous pouvez porter plainte auprès du Commissariat à la protection de la vie privée du Canada ou du commissaire à la protection de la vie privée de votre province.",
        ],
      },
      {
        title: "Enfants",
        body: ["Ce site Web ne s’adresse pas aux personnes de moins de 16 ans, et nous ne recueillons pas sciemment leurs renseignements."],
      },
      {
        title: "Lorsqu’une campagne utilise Writ",
        body: [
          "Lorsque le produit Writ sera lancé, des campagnes, des associations de circonscription, des bureaux et des groupes de défense d’intérêts l’utiliseront pour gérer leurs propres sympathisants et contacts. Ce sont eux qui décident des renseignements qu’ils recueillent et des raisons pour lesquelles ils le font; Writ les traite pour leur compte, conformément à l’Addenda sur le traitement des données. Si vous figurez sur l’une de leurs listes, veuillez d’abord communiquer avec eux; nous les aiderons à vous répondre.",
          "Les courriels envoyés par Writ ne contiennent jamais d’image cachée servant à savoir si vous les avez ouverts. Lorsque le suivi des clics est activé, un lien dans le courriel passe d’abord par notre fournisseur de courriel, Amazon SES, qui indique à Writ que le lien a été cliqué et à quel moment, afin que l’expéditeur sache combien de personnes l’ont suivi. Le lien de désabonnement n’est jamais suivi. Le suivi des clics est désactivé pour l’instant; nous mettrons à jour la présente politique avant de l’activer.",
        ],
      },
      {
        title: "Modifications de la présente politique",
        body: ["Si nous modifions la présente politique, nous mettrons à jour la date en haut de cette page. Si une modification est importante, nous en informerons par courriel les personnes inscrites à la liste d’attente avant son entrée en vigueur."],
      },
      {
        title: "Nous joindre",
        body: ["Notre responsable de la protection des renseignements personnels est responsable de la présente politique. Écrivez à {privacyEmail} ou par la poste à {entity}, {address}."],
      },
    ],
  },

  terms: {
    title: "Conditions d’utilisation",
    description: "Les conditions d’utilisation du site Web de Writ.",
    intro: [
      "Les présentes conditions s’appliquent lorsque vous utilisez ce site Web. Elles constituent une entente entre vous et {entity} (« Writ », « nous »). Des conditions distinctes s’appliqueront à l’utilisation du produit Writ.",
      "En utilisant ce site Web, vous acceptez les présentes conditions. Si vous ne les acceptez pas, veuillez ne pas l’utiliser.",
    ],
    sections: [
      {
        title: "Utilisation de ce site Web",
        body: [
          "Vous pouvez utiliser ce site Web pour vous renseigner sur Writ. Veuillez ne pas tenter d’en perturber le fonctionnement, d’accéder à des parties qui ne sont pas publiques ni d’en extraire des renseignements par des moyens automatisés. La Politique d’utilisation acceptable s’applique également à vous.",
        ],
      },
      {
        title: "Ce que décrit ce site Web",
        body: [
          "Ce site Web décrit Writ tel qu’il est en cours de développement. Certaines fonctionnalités mentionnées sont prévues et ne sont pas encore offertes, et les plans peuvent changer. Les images du produit utilisent des noms et des chiffres fictifs. Rien sur ce site Web ne constitue une offre de fournir une fonctionnalité précise à une date précise.",
        ],
      },
      {
        title: "Propriété",
        body: [
          "Le site Web, ses textes, sa conception ainsi que le nom et le logo Writ nous appartiennent. Facebook et Instagram sont des marques de commerce de Meta Platforms, Inc. et X est une marque de commerce de X Corp.; Writ n’est ni affilié à ces entreprises ni approuvé par elles. Les autres noms appartiennent à leurs propriétaires respectifs.",
        ],
      },
      {
        title: "Aucune garantie",
        body: [
          "Le site Web est fourni tel quel. Nous nous efforçons de le maintenir exact et accessible, mais nous ne promettons pas qu’il le sera toujours.",
        ],
      },
      {
        title: "Limitation de notre responsabilité",
        body: [
          "Dans la mesure permise par la loi, nous ne sommes pas responsables des pertes indirectes ou consécutives découlant de votre utilisation de ce site Web. Rien dans les présentes conditions ne limite les droits auxquels vous ne pouvez renoncer en vertu des lois sur la protection du consommateur, y compris la Loi sur la protection du consommateur du Québec lorsqu’elle s’applique.",
        ],
      },
      {
        title: "Liens vers d’autres sites Web",
        body: ["Les liens vers d’autres sites Web sont fournis pour votre commodité. Nous ne sommes pas responsables de leur contenu ni de leurs pratiques en matière de protection des renseignements personnels."],
      },
      {
        title: "Droit applicable",
        body: [
          "Les présentes conditions sont régies par les lois de {province} et par les lois fédérales du Canada qui s’y appliquent. Si vous résidez au Québec, la loi du Québec s’applique également dans la mesure où elle doit s’appliquer.",
        ],
      },
      {
        title: "Modifications des présentes conditions",
        body: ["Nous pouvons mettre à jour les présentes conditions. Nous changerons alors la date en haut de cette page, et les nouvelles conditions s’appliqueront à partir de ce moment."],
      },
      {
        title: "Nous joindre",
        body: ["Questions sur les présentes conditions : {contactEmail}, ou par la poste à {entity}, {address}."],
      },
    ],
  },

  dpa: {
    title: "Addenda sur le traitement des données",
    description: "Comment Writ traite les renseignements personnels pour le compte des campagnes et des organisations qui l’utilisent.",
    intro: [
      "Le présent addenda fait partie de l’entente entre {entity} (« Writ ») et chaque client qui utilise le produit Writ (« vous »). Il s’applique lorsque Writ traite des renseignements personnels pour votre compte : vos sympathisants, vos contacts, vos bénévoles, vos commettants et les messages que vous échangez avec eux.",
      "Il entre en vigueur au lancement du produit Writ. D’ici là, Writ ne détient aucune donnée de client.",
    ],
    short: [
      "Vos données vous appartiennent. Writ les utilise uniquement pour vous fournir le service.",
      "Elles sont conservées au Canada et séparées des données de tous les autres clients.",
      "Nous ne les vendons jamais, ne les combinons jamais avec les données d’un autre client et ne les utilisons jamais pour entraîner des modèles d’intelligence artificielle.",
      "Nous vous informons rapidement de toute atteinte à la sécurité et supprimons vos données lorsque vous partez.",
    ],
    sections: [
      {
        title: "Rôles",
        body: [
          "Vous décidez des renseignements personnels à recueillir et des raisons de le faire, et il vous incombe de disposer d’un fondement juridique et de tout consentement nécessaire, y compris en vertu de la LCAP pour les messages que vous envoyez. Writ est votre fournisseur de services : il traite les renseignements uniquement selon vos instructions et pour fournir le service.",
        ],
      },
      {
        title: "Vos instructions",
        body: [
          "Writ traite vos données uniquement de la manière décrite dans votre entente et dans le présent addenda, et selon les directives que vous donnez au moyen du produit. Si nous estimons qu’une instruction contrevient à la loi, nous vous en aviserons.",
        ],
      },
      {
        title: "Séparation des autres clients",
        body: [
          "Les clients de Writ sont souvent des adversaires. Les données de chaque client sont conservées dans un espace qui lui est propre : la base de données garantit que les utilisateurs d’un client ne peuvent jamais consulter ni modifier les dossiers d’un autre. Nous ne combinons, ne comparons, ne communiquons ni ne vendons jamais de données d’un client à l’autre, et nous n’utilisons jamais les données sur les électeurs ou les sympathisants à nos propres fins.",
        ],
      },
      {
        title: "Sécurité",
        body: [
          {
            list: [
              "Les données sont conservées dans la région Canada (Centre) d’Amazon Web Services et sont chiffrées au repos et en transit.",
              "Chaque compte utilise la vérification en deux étapes.",
              "Les actions sensibles, comme les exportations, les importations, les changements de rôle, les suppressions et les envois, sont consignées dans un journal d’audit qui ne peut pas être modifié.",
              "Seuls les propriétaires et les administrateurs peuvent exporter des données.",
              "Le personnel de Writ n’y a accès que lorsqu’il en a besoin pour exploiter le service ou en assurer le soutien.",
            ],
          },
        ],
      },
      {
        title: "Confidentialité",
        body: ["Toutes les personnes chez Writ qui peuvent accéder à vos données sont tenues d’en préserver la confidentialité."],
      },
      {
        title: "Sous-traitants",
        body: [
          "Writ fait appel aux sous-traitants énumérés à la page Sous-traitants. Chacun est lié par des conditions écrites qui protègent vos données au moins aussi bien que le présent addenda. Nous vous donnerons un préavis de 30 jours avant d’en ajouter ou d’en remplacer un, et vous pourrez vous y opposer; si nous ne pouvons pas résoudre votre objection, vous pourrez mettre fin à l’entente.",
        ],
      },
      {
        title: "Lieu de conservation des données",
        body: ["Vos données sont conservées et traitées au Canada. Nous ne les transférerons pas à l’extérieur du Canada sans vous en informer à l’avance."],
      },
      {
        title: "Vous aider à respecter vos obligations",
        body: [
          "Nous vous aidons à répondre aux personnes qui demandent à consulter, à corriger ou à supprimer leurs renseignements, ainsi qu’aux autorités de protection des renseignements personnels. Le produit vous permet de consigner le consentement et les retraits de consentement de chaque personne, pour chaque canal.",
        ],
      },
      {
        title: "Atteintes à la sécurité",
        body: [
          "Si nous confirmons une atteinte à la sécurité touchant vos données, nous vous en aviserons sans délai indu et dans les 72 heures, en vous communiquant ce que nous savons, et nous vous aiderons à aviser les personnes concernées et les autorités de réglementation lorsque cela est requis.",
        ],
      },
      {
        title: "Fin du service",
        body: [
          "À la fin de votre entente, vous pouvez exporter vos données pendant 30 jours. Nous les supprimons ensuite dans un délai de 90 jours, y compris des copies de sauvegarde à mesure qu’elles expirent, sauf si la loi nous oblige à les conserver.",
        ],
      },
      {
        title: "Vérifications",
        body: ["Sur demande, nous vous fournissons les renseignements dont vous avez raisonnablement besoin pour confirmer que nous respectons le présent addenda."],
      },
      {
        title: "Nous joindre",
        body: ["Questions sur le présent addenda : {privacyEmail}."],
      },
    ],
  },

  "acceptable-use": {
    title: "Politique d’utilisation acceptable",
    description: "Ce à quoi Writ peut servir, et ce à quoi il ne doit pas servir.",
    intro: [
      "Writ sert à rassembler des personnes autour d’une cause, d’une campagne ou d’une communauté. La présente politique précise ce à quoi il ne doit pas servir. Elle s’applique à toute personne qui utilise Writ ou ce site Web, en plus des Conditions d’utilisation.",
    ],
    sections: [
      {
        title: "Respecter la loi",
        body: [
          "Utilisez Writ uniquement d’une manière conforme aux lois qui s’appliquent à vous, notamment les lois électorales comme la Loi électorale du Canada et les lois électorales provinciales, la Loi canadienne anti-pourriel, les lois sur la protection des renseignements personnels et les règles du CRTC sur les appels et les messages texte, y compris l’inscription au Registre de communication avec les électeurs lorsqu’elle s’applique.",
        ],
      },
      {
        title: "Communiquer avec les gens de façon appropriée",
        body: [
          {
            list: [
              "N’envoyez de messages qu’aux personnes qui ont accepté d’avoir de vos nouvelles ou que la loi vous permet de joindre.",
              "Donnez suite rapidement à chaque désabonnement et à chaque retrait de consentement.",
              "Ne téléversez pas de listes que vous avez achetées, obtenues par moissonnage ou que vous n’aviez pas le droit d’utiliser.",
            ],
          },
        ],
      },
      {
        title: "Être honnête",
        body: [
          {
            list: [
              "Ne vous faites pas passer pour un candidat, un représentant officiel, un organisme électoral ou toute autre personne.",
              "Ne diffusez pas de fausses informations sur la façon, le moment ou l’endroit où voter.",
              "Indiquez clairement lorsqu’une image, un enregistrement audio ou une vidéo a été généré ou modifié.",
            ],
          },
        ],
      },
      {
        title: "Respecter les gens",
        body: [
          "N’utilisez pas Writ pour harceler, menacer ou intimider qui que ce soit, pour fomenter la haine contre un groupe identifiable ou pour communiquer les renseignements personnels de quiconque sans en avoir le droit.",
        ],
      },
      {
        title: "Préserver la sécurité de Writ",
        body: [
          "Ne partagez pas de comptes, ne tentez pas de contourner la vérification en deux étapes ou les contrôles d’accès, ne sondez ni ne testez la sécurité de Writ sans notre autorisation écrite et ne tentez pas de consulter les données d’une autre organisation.",
        ],
      },
      {
        title: "Plateformes connectées",
        body: ["Lorsque vous connectez Facebook, Instagram ou d’autres services, leurs règles s’appliquent également."],
      },
      {
        title: "Nos mesures en cas d’usage abusif",
        body: [
          "Si nous croyons que Writ fait l’objet d’un usage abusif, nous pouvons retirer du contenu, interrompre les envois ou suspendre un compte. Nous vous en indiquerons la raison, sauf si la loi nous en empêche ou si cela mettrait des personnes en danger.",
        ],
      },
      {
        title: "Signaler un usage abusif",
        body: ["Écrivez à {contactEmail}. Nous examinons chaque signalement."],
      },
    ],
  },

  cookies: {
    title: "Politique relative aux témoins",
    description: "Les témoins qu’utilise ce site Web, et ce qu’il n’utilise pas.",
    intro: [
      "Ce site Web utilise deux témoins (cookies) : l’un mémorise la langue que vous avez choisie, l’autre votre réponse à la fenêtre sur les témoins. Il n’utilise aucun témoin d’analyse, de publicité ou de médias sociaux, et il ne vous suit pas sur d’autres sites Web.",
    ],
    sections: [
      {
        title: "Les témoins que nous utilisons",
        body: [
          {
            table: {
              head: ["Nom", "Rôle", "Type", "Durée"],
              rows: [
                ["NEXT_LOCALE", "Mémorise si vous lisez en anglais ou en français.", "Nécessaire au fonctionnement du site; installé par ce site Web", "Jusqu’à la fermeture de votre navigateur"],
                ["writ-cookie-choice", "Mémorise si vous avez choisi « Tout accepter » ou « Nécessaires seulement », pour que la fenêtre ne vous le redemande pas.", "Nécessaire au fonctionnement du site; installé par ce site Web", "180 jours"],
              ],
            },
          },
        ],
      },
      {
        title: "Rapports d’erreur",
        body: [
          "Si vous choisissez « Tout accepter », votre navigateur nous envoie un rapport quand une page de ce site Web ne fonctionne pas, pour que nous puissions la corriger. Les noms, les adresses courriel, les détails de la requête et les messages sont retirés avant l’envoi, et aucun témoin n’est installé pour cela. Avec « Nécessaires seulement », aucun rapport n’est envoyé. Vous pouvez changer votre réponse à tout moment avec « Paramètres des témoins », au bas de chaque page.",
        ],
      },
      {
        title: "Stockage dans votre navigateur",
        body: [
          "Lorsque le produit Writ sera offert, il pourra enregistrer des préférences d’affichage, comme une barre latérale réduite, dans le stockage de votre navigateur. Elles restent sur votre appareil et ne nous sont jamais transmises.",
        ],
      },
      {
        title: "Ce que nous n’utilisons pas",
        body: ["Aucun outil d’analyse, aucune publicité ni reciblage, aucun pixel de médias sociaux et aucun suivi par des tiers."],
      },
      {
        title: "Gestion des témoins",
        body: [
          "Vous pouvez bloquer ou supprimer les témoins dans les paramètres de votre navigateur. Si vous bloquez le témoin de langue, le site Web fonctionne quand même; il pourrait simplement demander de nouveau votre langue à votre navigateur.",
        ],
      },
      {
        title: "Modifications et coordonnées",
        body: ["Si nous commençons à utiliser un autre témoin, nous l’indiquerons d’abord ici, et vous le redemanderons s’il n’est pas nécessaire au fonctionnement du site. Questions : {privacyEmail}."],
      },
    ],
  },

  subprocessors: {
    title: "Sous-traitants",
    description: "Les entreprises qui traitent des renseignements personnels pour le compte de Writ.",
    intro: [
      "Voici les entreprises qui conservent ou traitent des renseignements personnels pour Writ. Chacune ne peut les utiliser que pour nous fournir son service, conformément à des conditions écrites.",
    ],
    sections: [
      {
        title: "Ce site Web et la liste d’attente",
        body: [
          {
            companies: [
              { name: "Vercel", logo: "vercel", what: "Héberge ce site Web.", where: "Canada (Montréal)" },
              { name: "Neon", logo: "neon", what: "Conserve les inscriptions à la liste d’attente que nous détenons encore.", where: "États-Unis (AWS US East, Virginie)" },
            ],
          },
        ],
      },
      {
        title: "Le produit Writ, dès son lancement",
        body: [
          {
            companies: [
              { name: "Amazon Web Services", logo: "aws", what: "Hébergement, base de données, stockage de fichiers et envoi de courriels.", where: "Canada (Centre), Montréal" },
              { name: "Zitadel", logo: "zitadel", what: "Connexion des équipes et vérification en deux étapes.", where: "Sera exploité au Canada avant le lancement" },
              { name: "Sentry", logo: "sentry", what: "Rapports d’erreurs de l’application et de ce site Web. Les noms, adresses courriel, détails des requêtes et messages sont retirés avant l’envoi d’un rapport.", where: "{errorsRegion}" },
            ],
          },
        ],
      },
      {
        title: "Ce qui n’est pas un sous-traitant",
        body: [
          "Facebook, Instagram et X ne sont pas des sous-traitants de Writ. Les campagnes y connectent leurs propres comptes, et les messages et publications transitent par ces plateformes selon leurs propres conditions.",
        ],
      },
      {
        title: "Modifications",
        body: ["Nous mettons à jour cette page avant qu’un nouveau sous-traitant commence ses activités, et nous donnons aux clients un préavis de 30 jours. Questions : {privacyEmail}."],
      },
    ],
  },
  accessibility: {
    title: "Accessibilité",
    description: "Comment Writ s’efforce d’être utilisable par tous, ce qui manque encore et comment nous le signaler.",
    intro: [
      "Writ est utilisé par des bureaux de circonscription, des campagnes et des groupes de défense des intérêts, ainsi que par les personnes qui leur écrivent. Tout le monde doit pouvoir s’en servir, quels que soient l’appareil, le navigateur ou la technologie d’assistance utilisés.",
    ],
    short: [
      "Nous visons à respecter les Règles pour l’accessibilité des contenus Web (WCAG) 2.1, niveau AA.",
      "Writ n’a pas encore été évalué par un expert indépendant en accessibilité.",
      "Signalez-nous tout obstacle à {contactEmail} : nous vous aiderons autrement pendant que nous le corrigeons.",
    ],
    sections: [
      {
        title: "Ce que nous faisons",
        body: [
          {
            list: [
              "Chaque page fonctionne au clavier seul et montre où se trouve le clavier.",
              "Les champs de formulaire ont des étiquettes, et les erreurs disent ce qui ne va pas et comment le corriger.",
              "Le texte et les commandes respectent les rapports de contraste des WCAG, et les pages fonctionnent encore quand le texte est agrandi à 200 %.",
              "Les pages sont construites avec des titres, des repères et des listes que les lecteurs d’écran annoncent.",
              "Tout est en français et en anglais, et chaque page indique sa langue.",
              "Les animations de ce site s’arrêtent quand votre appareil demande moins de mouvement.",
            ],
          },
        ],
      },
      {
        title: "Ce qui manque encore",
        body: [
          {
            list: [
              "Les images du produit sur ce site sont des illustrations avec des données fictives. Elles sont décrites en texte, mais pas dans tous leurs détails.",
              "Les rapports imprimés ou enregistrés en PDF depuis Writ ne sont pas encore balisés pour les lecteurs d’écran.",
              "Les images et fichiers envoyés à un bureau par Facebook, Instagram ou courriel ne peuvent être plus accessibles qu’ils ne l’ont été à leur création.",
            ],
          },
        ],
      },
      {
        title: "Autres formats",
        body: ["Si vous avez besoin d’un contenu de Writ ou de ce site dans un autre format, comme en gros caractères ou en texte brut, écrivez-nous à {contactEmail}."],
      },
      {
        title: "Signaler un obstacle",
        body: [
          "Écrivez à {contactEmail} en indiquant la page, ce que vous tentiez de faire et ce qui vous en a empêché. Nous répondons dans un délai de cinq jours ouvrables et vous dirons quand le problème sera corrigé.",
          "Par la poste : {entity}, {address}.",
        ],
      },
    ],
  },
  "data-deletion": {
    title: "Suppression des données",
    description: "Ce que Writ reçoit de Facebook et d’Instagram, et comment le faire supprimer.",
    intro: [
      "Writ est un logiciel que des organisations, comme des bureaux, des campagnes, des groupes de défense des intérêts, des organismes de bienfaisance et des entreprises, utilisent pour lire les messages et les commentaires que des personnes envoient à leurs pages Facebook et à leurs comptes Instagram, et pour y répondre. Cette page explique ce que Writ reçoit de Meta et comment le faire supprimer.",
    ],
    short: [
      "Si vous avez écrit à la page ou au compte Instagram d’une organisation, c’est elle qui décide de ce qu’elle conserve. Adressez-vous d’abord à elle; nous vous aiderons si elle ne répond pas.",
      "Si vous avez connecté une page à Writ, la déconnecter dans Writ ou retirer Writ dans les paramètres de Facebook empêche Writ de recevoir quoi que ce soit de nouveau.",
      "Écrivez à {privacyEmail} pour nous demander de supprimer des renseignements. Nous répondons dans les 30 jours.",
    ],
    sections: [
      {
        title: "Ce que Writ reçoit de Meta",
        body: [
          {
            list: [
              "Le nom et l’identifiant Meta de chaque page Facebook et compte Instagram qu’une organisation connecte, et une clé de Meta qui permet à Writ de lire ses messages et d’y répondre. La clé est conservée chiffrée.",
              "Les messages et commentaires que des personnes envoient à ces comptes, les réponses de l’organisation, ainsi que le nom et l’identifiant Meta de chaque personne qui écrit. Meta donne à une personne un identifiant différent sur chaque page.",
            ],
          },
          "Writ utilise ces renseignements uniquement pour que l’organisation puisse lire ses messages et y répondre. Nous ne les vendons jamais, ne les utilisons jamais à des fins publicitaires et ne nous en servons jamais pour entraîner des modèles d’IA.",
        ],
      },
      {
        title: "Si vous avez écrit à une organisation",
        body: [
          "Vos messages et commentaires sont conservés pour l’organisation à qui vous avez écrit, qui décide de ce qu’elle garde (voir l’addenda sur le traitement des données). Demandez-lui de les supprimer. Son équipe peut supprimer la conversation dans Writ, et Writ l’efface alors définitivement en moins d’un jour.",
          "Si l’organisation ne répond pas, ou si vous ne savez pas laquelle conserve vos messages, écrivez à {privacyEmail}. Indiquez-nous le nom de la page ou du compte Instagram à qui vous avez écrit et à peu près quand. Nous transmettrons votre demande à l’organisation, l’aiderons à y donner suite et vous dirons ce qui a été fait.",
        ],
      },
      {
        title: "Si vous avez connecté une page ou un compte Instagram",
        body: [
          {
            list: [
              "Dans Writ : un propriétaire ou un administrateur de l’espace de travail déconnecte le compte. Writ oublie la clé aussitôt et cesse de recevoir ses messages.",
              "Sur Facebook : retirez Writ sous Paramètres et confidentialité → Paramètres → Intégrations professionnelles. Meta empêche alors la clé de Writ de fonctionner.",
            ],
          },
          "Dans les deux cas, les conversations déjà reçues restent dans l’espace de travail jusqu’à ce que son équipe les supprime. Pour les faire supprimer, supprimez-les dans Writ ou écrivez-nous à {privacyEmail}.",
        ],
      },
      {
        title: "Nous joindre",
        body: ["Écrivez à {privacyEmail} ou, par la poste : {entity}, {address}."],
      },
    ],
  },
};
