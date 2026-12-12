package starter

import "github.com/Writ-HQ/writ/api/internal/tenants"

// This file is the whole starter table (decision 0066): the goals each
// kind of workspace is offered, the sections each goal shows, and the
// items each kind and goal start with. Like the permission table it is
// explicit, and a test pins it.
//
// The content is a placeholder, in neutral words, until the pilot office
// and people who have run a campaign and a charity have reviewed it
// (decision 0066, Not done).

// Goal is what a new workspace wants to do first. The values match the
// SetupGoal enum in the API contract.
type Goal string

// The goals.
const (
	GoalRequests    Goal = "requests"
	GoalNewsletters Goal = "newsletters"
	GoalSocial      Goal = "social"
	GoalSignups     Goal = "signups"
	GoalVolunteers  Goal = "volunteers"
	GoalPayments    Goal = "payments"
)

// Goals lists every goal, in the order the questions show them.
var Goals = []Goal{GoalRequests, GoalNewsletters, GoalSocial, GoalSignups, GoalVolunteers, GoalPayments}

// goalSections are the sections each goal shows. A section in a pack the
// kind does not have is left out (sectionPacks).
var goalSections = map[Goal][]tenants.Section{
	GoalRequests:    {tenants.SectionMap, tenants.SectionCasework, tenants.SectionTasks},
	GoalNewsletters: {tenants.SectionEmail},
	GoalSocial:      {tenants.SectionInbox, tenants.SectionReplies, tenants.SectionPosts},
	GoalSignups:     {tenants.SectionForms, tenants.SectionEvents, tenants.SectionPetitions},
	GoalVolunteers:  {tenants.SectionVolunteers, tenants.SectionShifts},
	GoalPayments:    {tenants.SectionPayments, tenants.SectionMemberships},
}

// sectionPacks are the sections that need a pack, as the web app's sidebar
// says (a test pins the two).
var sectionPacks = map[tenants.Section]tenants.Pack{
	tenants.SectionPayments:    tenants.PackPayments,
	tenants.SectionMemberships: tenants.PackNonprofit,
	tenants.SectionShifts:      tenants.PackNonprofit,
	tenants.SectionPetitions:   tenants.PackPetitions,
}

// goalPacks are the goals only a kind with the pack is offered.
var goalPacks = map[Goal]tenants.Pack{
	GoalPayments: tenants.PackPayments,
}

// ItemType is what a starter item is. The values match StarterItem's type
// in the API contract.
type ItemType string

// The item types, in the order they are made: tags first, as a form adds
// them.
const (
	TypeTag      ItemType = "tag"
	TypeTopic    ItemType = "case_topic"
	TypeForm     ItemType = "signup_form"
	TypeTemplate ItemType = "mail_template"
)

var typeOrder = []ItemType{TypeTag, TypeTopic, TypeForm, TypeTemplate}

// Text is words in English and French.
type Text struct{ EN, FR string }

// Item is something a new workspace starts with. A tag or a topic is
// named in the workspace's default language. A form has its text in both
// languages, which a form needs; a template only in the workspace's.
type Item struct {
	ID   string
	Type ItemType
	Name Text
	// A form's title, introduction and thanks, and the ids of the tags it
	// adds (those left on).
	Title, Intro, Thanks Text
	Tags                 []string
	// A template's subject and body.
	Subject, Body Text
}

func tag(id string, en, fr string) Item {
	return Item{ID: "tag." + id, Type: TypeTag, Name: Text{en, fr}}
}

func topic(id string, en, fr string) Item {
	return Item{ID: "topic." + id, Type: TypeTopic, Name: Text{en, fr}}
}

var (
	tagNewsletter  = tag("newsletter", "Newsletter", "Infolettre")
	tagEvent       = tag("event", "Event", "Événement")
	tagVolunteer   = tag("volunteer", "Volunteer", "Bénévole")
	tagSignRequest = tag("sign_request", "Sign request", "Demande de pancarte")
	tagDonor       = tag("donor", "Donor", "Donateur ou donatrice")
	tagMember      = tag("member", "Member", "Membre")
	tagCustomer    = tag("customer", "Customer", "Client")
	tagLead        = tag("lead", "Lead", "Client potentiel")

	topicImmigration = topic("immigration", "Immigration", "Immigration")
	topicHousing     = topic("housing", "Housing", "Logement")
	topicBenefits    = topic("benefits", "Benefits", "Prestations")
	topicTaxes       = topic("taxes", "Taxes", "Impôts")
	topicQuestion    = topic("question", "Question", "Question")
	topicEvent       = topic("event", "Event", "Événement")
	topicServices    = topic("services", "Services", "Services")
	topicComplaint   = topic("complaint", "Complaint", "Plainte")
	topicOther       = topic("other", "Other", "Autre")

	formNewsletter = Item{
		ID: "form.newsletter", Type: TypeForm, Name: Text{"Newsletter sign-up", "Inscription à l’infolettre"},
		Title:  Text{"Get our newsletter", "Recevez notre infolettre"},
		Intro:  Text{"Leave your email address to hear about our news and events.", "Laissez votre adresse courriel pour être informé de nos nouvelles et de nos événements."},
		Thanks: Text{"Thank you: you are on our list.", "Merci : vous êtes inscrit à notre liste."},
		Tags:   []string{tagNewsletter.ID},
	}
	formVolunteer = Item{
		ID: "form.volunteer", Type: TypeForm, Name: Text{"Volunteer sign-up", "Inscription des bénévoles"},
		Title:  Text{"Volunteer with us", "Devenez bénévole"},
		Intro:  Text{"Leave your details and we will be in touch about ways to help.", "Laissez vos coordonnées et nous vous parlerons des façons d’aider."},
		Thanks: Text{"Thank you for offering to help.", "Merci de votre offre d’aide."},
		Tags:   []string{tagVolunteer.ID},
	}
	formSupporter = Item{
		ID: "form.supporter", Type: TypeForm, Name: Text{"Stay in touch", "Restez en contact"},
		Title:  Text{"Stay in touch", "Restez en contact"},
		Intro:  Text{"Leave your email address to hear how your support makes a difference.", "Laissez votre adresse courriel pour savoir comment votre appui fait une différence."},
		Thanks: Text{"Thank you for staying in touch.", "Merci de rester en contact."},
		Tags:   []string{tagMember.ID},
	}
	formContact = Item{
		ID: "form.contact", Type: TypeForm, Name: Text{"Contact us", "Contactez-nous"},
		Title:  Text{"Keep in touch", "Gardons le contact"},
		Intro:  Text{"Leave your email address and we will let you know what is new.", "Laissez votre adresse courriel et nous vous tiendrons au courant de nos nouveautés."},
		Thanks: Text{"Thank you: we will be in touch.", "Merci : nous vous écrirons bientôt."},
		Tags:   []string{tagLead.ID},
	}

	templateNewsletter = Item{
		ID: "template.newsletter", Type: TypeTemplate, Name: Text{"Newsletter", "Infolettre"},
		Subject: Text{"Our latest news", "Nos dernières nouvelles"},
		Body: Text{
			"Hello,\n\nHere is what we have been working on.\n\n[Your news here]\n\nThank you for reading.",
			"Bonjour,\n\nVoici ce que nous avons fait ces derniers temps.\n\n[Vos nouvelles ici]\n\nMerci de nous lire.",
		},
	}
	templateVolunteers = Item{
		ID: "template.volunteer_call", Type: TypeTemplate, Name: Text{"Call for volunteers", "Appel aux bénévoles"},
		Subject: Text{"Can you lend a hand?", "Pouvez-vous nous donner un coup de main?"},
		Body: Text{
			"Hello,\n\nWe are looking for volunteers for [what and when].\n\nReply to this email if you can help.\n\nThank you.",
			"Bonjour,\n\nNous cherchons des bénévoles pour [quoi et quand].\n\nRépondez à ce courriel si vous pouvez aider.\n\nMerci.",
		},
	}
)

// kindItems are what every workspace of the kind is offered, whatever its
// goals: its tags.
var kindItems = map[tenants.Kind][]Item{
	tenants.KindOffice:   {tagNewsletter, tagEvent},
	tenants.KindCampaign: {tagVolunteer, tagSignRequest, tagDonor},
	tenants.KindAdvocacy: {tagDonor, tagVolunteer, tagMember},
	tenants.KindCharity:  {tagDonor, tagVolunteer, tagMember},
	tenants.KindBusiness: {tagCustomer, tagLead},
}

// goalItems are what each kind is offered for each goal. A goal with
// nothing to start with (social media, payments) has no line.
var goalItems = map[tenants.Kind]map[Goal][]Item{
	tenants.KindOffice: {
		GoalRequests:    {topicImmigration, topicHousing, topicBenefits, topicTaxes, topicOther},
		GoalNewsletters: {templateNewsletter},
		GoalSignups:     {formNewsletter},
		GoalVolunteers:  {tagVolunteer, templateVolunteers},
	},
	tenants.KindCampaign: {
		GoalRequests:    {topicQuestion, topicEvent, topicOther},
		GoalNewsletters: {tagNewsletter, templateNewsletter},
		GoalSignups:     {formVolunteer},
		GoalVolunteers:  {templateVolunteers},
	},
	tenants.KindAdvocacy: {
		GoalRequests:    {topicQuestion, topicServices, topicOther},
		GoalNewsletters: {tagNewsletter, templateNewsletter},
		GoalSignups:     {formSupporter},
		GoalVolunteers:  {templateVolunteers},
	},
	tenants.KindCharity: {
		GoalRequests:    {topicQuestion, topicServices, topicOther},
		GoalNewsletters: {tagNewsletter, templateNewsletter},
		GoalSignups:     {formSupporter},
		GoalVolunteers:  {templateVolunteers},
	},
	tenants.KindBusiness: {
		GoalRequests:    {topicQuestion, topicComplaint, topicOther},
		GoalNewsletters: {tagNewsletter, templateNewsletter},
		GoalSignups:     {formContact},
		GoalVolunteers:  {tagVolunteer, templateVolunteers},
	},
}
