// The faces a person may choose on the profile page (decision 0073): every
// drawing in @winkfold/avatars, sorted for the picker's tabs. The people in
// the profiles pack are sorted by how they are drawn; anyone may choose any.
// A test checks this against the package, so a new version's faces are not
// missed.

const ids = (pack: string, slugs: string) => slugs.split(/\s+/).map((slug) => `${pack}/${slug}`);

export const WOMEN = ids(
  "profiles",
  "blue-visor brush-pompadour flower-bob green-helmet hero-side-part hero-yellow-band scalloped-bob silver-bun swept-bun victory-roll yellow-bow yellow-hard-hat",
);

export const MEN = ids(
  "profiles",
  "bald-moustache blue-boater charcoal-fade chestnut-fringe combed-side-part copper-side-part crown-tuft felt-fedora first-curl flat-top golden-quiff grey-ball-cap notched-fringe rolled-quiff round-frames square-frames temple-comb warm-receding",
);

export const CHARACTERS = [
  ...ids("profiles", "tabby-cat floppy-dog"),
  ...ids(
    "doodles",
    "side-eye frustrated frowning gritting-teeth outraged grimacing unimpressed sulking squealing tongue-out winking sparkling starry-grin smirking blissful beaming laughing-tear sunglasses heart-eyes shy",
  ),
  ...ids(
    "blocks",
    "dismayed-towers bright-eyed bummed-stagger tall-deadpan side-eye-smirk suspicious-glare squint-grumble manic-glee unbothered-lids shocked-monolith mischievous-plot zen-bliss existential-void furious-furnace shy-glance wink-swagger dizzy-scale snooze-drift cheeky-bleb ecstatic-pop sunny-grin curious-tilt cozy-doze gentle-calm starry-beam thoughtful-hm",
  ),
  ...ids("bloom", "chuckle peeking drowsy wink oops pout smirk giddy"),
  ...ids(
    "stamps",
    "wink smirk deadpan side-eye shades beaming dissociate under-review bluffing stifled-laugh processing delighted startled fuming teary drowsy",
  ),
  ...ids(
    "pixels",
    "beret headphones ball-cap beanie shades cat-ears sprout blossom crown goggles bucket-hat side-sweep spark bow grump tilted-nap",
  ),
];

export const PEOPLE = [...WOMEN, ...MEN];

const CHOICES = new Set([...PEOPLE, ...CHARACTERS]);

/** Whether an id from the API is a face the web app can draw. */
export function isAvatarChoice(id: string | null | undefined): id is string {
  return id != null && CHOICES.has(id);
}

/** The pack an id belongs to: "profiles", "doodles" and so on. */
export function packOf(id: string): string {
  return id.slice(0, id.indexOf("/"));
}
