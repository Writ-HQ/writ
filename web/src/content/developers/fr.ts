import type { DevGuide } from "./types";

export const fr: DevGuide = {
  title: "Développeurs",
  description: "Connectez vos propres outils à Writ avec des clés d’API et des webhooks.",
  intro: [
    "Writ offre une API pour vos propres outils : un script qui ajoute des personnes venues d’un autre système, un tableau de bord qui compte les dossiers ouverts, une synchronisation qui tient à jour un outil d’envoi de courriels. Un outil appelle l’API avec l’une des clés d’API de l’espace de travail, et Writ peut le prévenir d’un changement grâce aux webhooks.",
    "Les requêtes vont à {apiUrl}. Toutes les réponses sont en JSON, et toutes les heures en UTC.",
  ],
  contents: "Sur cette page",
  sections: [
    {
      id: "keys",
      title: "Obtenir une clé",
      body: [
        "Les propriétaires et les administrateurs créent les clés dans Paramètres, Clés d’API. Donnez à chaque clé le nom de l’outil qui l’utilisera, un rôle (administrateur, personnel ou bénévole, jamais plus que le vôtre) et une durée. Writ n’affiche la clé qu’une fois : copiez-la là où votre outil garde ses secrets. La même page indique l’identifiant de l’espace de travail, dont chaque adresse a besoin.",
        {
          list: [
            "Une clé agit au nom de la personne qui l’a créée, avec le rôle de la clé ou le rôle actuel de cette personne, le moins élevé des deux. Elle cesse de fonctionner quand cette personne quitte l’espace de travail.",
            "Une clé ne fonctionne que dans son propre espace de travail. Tout autre identifiant d’espace de travail répond `404`.",
            "Révoquez une clé dans Paramètres, Clés d’API, et elle s’arrête aussitôt. Un espace de travail a au plus 25 clés en service.",
            "Tout ce qui est fait avec une clé figure dans le journal d’activité de l’espace de travail.",
          ],
        },
      ],
    },
    {
      id: "requests",
      title: "Faire une requête",
      body: [
        "Envoyez la clé comme jeton porteur dans l’en-tête `Authorization`. L’identifiant de l’espace de travail figure dans le chemin de chaque requête.",
        { code: "request" },
        "Les recherches envoient leur texte dans le corps d’un `POST`, jamais dans l’adresse, pour que les noms et les adresses courriel restent hors des journaux.",
        { code: "search" },
      ],
    },
    {
      id: "access",
      title: "Ce qu’une clé peut faire",
      body: [
        "Une clé travaille avec les données courantes de l’espace de travail. Elle ne peut ni gérer l’équipe, les autres clés, les importations, les exportations ou les paramètres, ni envoyer de courriels. Tout ce qui n’est pas dans la référence répond `403` avec le code `permission_denied`.",
        {
          table: {
            head: ["Données", "Une clé peut"],
            rows: [
              ["Personnes", "Les lister, les chercher, les lire, les ajouter, les modifier, les supprimer et les restaurer; lire et consigner leur consentement; les changer de foyer; les lier à des organisations et entre elles; voir les envois qu’elles ont reçus"],
              ["Étiquettes, champs personnalisés, listes", "Lire les étiquettes et en ajouter; lire les champs personnalisés; lire les listes et les personnes qui y figurent"],
              ["Organisations", "Les lister, les chercher, les lire, les ajouter et les modifier, et voir leurs personnes"],
              ["Dossiers", "Lister, lire, ouvrir et modifier les dossiers; lire et ajouter des notes; lire l’historique; lire les sujets"],
              ["Formulaires d’inscription, envois", "Les lire"],
            ],
          },
        },
        "Ce qu’une clé peut faire dépend aussi de son rôle, comme pour une personne : la clé d’un bénévole ne voit que les listes assignées à la personne qui l’a créée.",
      ],
    },
    {
      id: "pages",
      title: "Pages de résultats",
      body: [
        "Les listes arrivent une page à la fois. Demandez jusqu’à 100 éléments avec `limit`. La réponse contient `data`, les éléments, et `page`; passez `page.next_cursor` comme `cursor` pour obtenir la page suivante, jusqu’à ce qu’il vaille `null`. Les curseurs sont opaques et de courte durée : ne les construisez pas et ne les conservez pas.",
        { code: "pages" },
      ],
    },
    {
      id: "errors",
      title: "Erreurs et limites",
      body: [
        "Toutes les erreurs ont le même corps. Fiez-vous à `code` pour décider quoi faire : il ne change jamais. `message` s’adresse à vous, en anglais, et `request_id` aide le soutien de Writ à retrouver la requête.",
        { code: "error" },
        {
          table: {
            head: ["Statut", "Code", "Quoi faire"],
            rows: [
              ["400, 422", "`bad_request`, `validation_failed`", "Corriger la requête; `details` nomme les champs"],
              ["401", "`unauthenticated`", "La clé est erronée, révoquée ou expirée : en créer une autre"],
              ["403", "`permission_denied`", "Le rôle de la clé ou l’API ne le permet pas"],
              ["404", "`not_found`", "Rien à cette adresse dans cet espace de travail"],
              ["409", "`conflict`", "Relire l’enregistrement et réessayer"],
              ["429", "`rate_limited`", "Attendre autant de secondes que l’indique `Retry-After`"],
              ["500, 503", "`internal_error`, `service_unavailable`", "Réessayer plus tard, en attendant un peu plus chaque fois"],
            ],
          },
        },
        "Chaque clé a sa propre limite de débit. Un outil qui attend comme le demande `Retry-After` ne perd aucune requête.",
      ],
    },
    {
      id: "webhooks",
      title: "Webhooks",
      body: [
        "Un webhook prévient votre outil quand quelque chose se produit, pour qu’il n’ait pas à redemander sans cesse. Les propriétaires et les administrateurs ajoutent un point de terminaison dans Paramètres, Webhooks : une adresse `https` et les événements à envoyer. Un espace de travail a au plus 10 points de terminaison. Writ affiche le secret du point de terminaison, `whsec_...`, quand il est ajouté et quand vous le remplacez avec Nouveau secret.",
        {
          list: [
            "`person.created`, `person.updated`, `person.deleted`, `person.restored`, `person.merged`",
            "`consent.changed`, `signup.confirmed`",
            "`case.opened`, `case.updated`, `case.closed`",
            "`membership.started`, `membership.renewed`, `membership.cancelled`",
            "`petition.signed`",
          ],
        },
        "Writ envoie chaque événement par un `POST` en JSON. Il ne contient que des identifiants. Si le point de terminaison est réglé pour inclure les renseignements personnels, les événements sur les personnes, les adhésions et les pétitions contiennent aussi la personne, telle que l’API la renvoie; les événements sur les dossiers jamais. Le bouton Envoyer un événement d’essai envoie un événement `webhook.test`.",
        { code: "payload" },
        "Chaque requête est signée comme le décrit la spécification Standard Webhooks, que la plupart des bibliothèques de webhooks savent vérifier. Vérifiez-la avant de vous fier au corps : calculez le HMAC-SHA256 de `webhook-id`, `webhook-timestamp` et du corps, joints par des points, avec le secret, et comparez-le à `webhook-signature`.",
        { code: "verify" },
        {
          list: [
            "Répondez par un `2xx` en moins de 10 secondes, puis faites le travail. Toute autre réponse est un échec.",
            "Un envoi échoué est retenté après 1 minute, 5 minutes, 15 minutes, 1 heure, 3 heures, 6 heures et 12 heures : huit tentatives en tout, sur environ une journée.",
            "`webhook-id` est le même à chaque tentative. Gardez les identifiants déjà traités et ignorez une répétition.",
            "Les événements peuvent arriver dans le désordre. Utilisez `created_at`, ou relisez l’enregistrement par l’API, pour connaître l’état le plus récent.",
            "Writ ne suit pas les redirections et refuse les adresses de réseaux privés.",
            "La page du point de terminaison, dans Paramètres, liste les envois récents et la raison de chaque échec.",
          ],
        },
      ],
    },
    {
      id: "reference",
      title: "Référence",
      body: [
        "La référence décrit chaque opération qu’une clé peut appeler, avec ses paramètres, ses réponses et ses erreurs. C’est un document OpenAPI 3.1 : vous pouvez l’ouvrir dans un client d’API ou en générer une bibliothèque cliente.",
      ],
    },
  ],
  reference: "Ouvrir la référence (OpenAPI, JSON)",
  apiUrlUnknown: "l’adresse de votre API Writ",
};
