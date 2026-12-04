import type { components } from "../api/schema.gen";

// Pictures on posts (decision 0034), as the post form and the post page
// handle them. Pure, so tests can check them. The API checks every rule
// again; these only let the form say what is wrong before sending.

type S = components["schemas"];
export type Media = S["SocialMedia"];
export type PostPicture = S["SocialPostPicture"];

/** The API's limits (uploadSocialMedia, SocialPostPictureInput). */
export const MAX_PICTURES = 10;
export const MAX_PICTURE_BYTES = 8 * 1024 * 1024;
export const MAX_ALT = 1000;
/** Instagram's caption limit, which the post's text and link must fit. */
export const MAX_INSTAGRAM_CAPTION = 2200;

/** A picture in the post form: as the API gave it, with its alternative text as typed. */
export type FormPicture = { media_id: string; alt_text: string; width: number; height: number };

export function toFormPictures(pictures: readonly PostPicture[] | undefined): FormPicture[] {
  return (pictures ?? []).map((p) => ({ media_id: p.media_id, alt_text: p.alt_text ?? "", width: p.width, height: p.height }));
}

export function fromMedia(m: Pick<Media, "id" | "width" | "height">): FormPicture {
  return { media_id: m.id, alt_text: "", width: m.width, height: m.height };
}

/** What a file is by its first bytes: the API reads them the same way, whatever the name says. */
export function pictureKind(head: Uint8Array): "jpeg" | "png" | null {
  if (head.length >= 3 && head[0] === 0xff && head[1] === 0xd8 && head[2] === 0xff) return "jpeg";
  const png = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];
  if (head.length >= png.length && png.every((b, i) => head[i] === b)) return "png";
  return null;
}

export type UploadProblem = "empty" | "too_large" | "not_picture" | "too_many";

/** Why a file cannot be uploaded, before sending it; null when it can. */
export function uploadProblem(size: number, head: Uint8Array, count: number): UploadProblem | null {
  if (count >= MAX_PICTURES) return "too_many";
  if (size === 0) return "empty";
  if (size > MAX_PICTURE_BYTES) return "too_large";
  if (!pictureKind(head)) return "not_picture";
  return null;
}

/** The list with the picture at `from` moved to `to`; the same list if either is out of range. */
export function move<T>(list: readonly T[], from: number, to: number): T[] {
  if (from === to || from < 0 || to < 0 || from >= list.length || to >= list.length) return [...list];
  const out = [...list];
  const [item] = out.splice(from, 1);
  out.splice(to, 0, item!);
  return out;
}

export type PictureProblem = "noPicture" | "ratio" | "caption" | "hashtags" | "mentions" | "altTooLong";

/** Instagram takes pictures from 4:5 (tall) to 1.91:1 (wide). */
export function instagramRatioOk(p: Pick<FormPicture, "width" | "height">): boolean {
  const r = p.width / p.height;
  return r >= 0.8 - 0.005 && r <= 1.91 + 0.005;
}

/** The caption Meta is sent: the text, and the link at the end. */
export function captionOf(text: string, link: string): string {
  return link.trim() ? `${text}\n\n${link.trim()}` : text;
}

/** What Instagram would refuse in a post, or null. */
export function instagramProblem(pictures: readonly Pick<FormPicture, "width" | "height">[], text: string, link: string): PictureProblem | null {
  if (pictures.length === 0) return "noPicture";
  if (!pictures.every(instagramRatioOk)) return "ratio";
  const caption = captionOf(text, link);
  if ([...caption].length > MAX_INSTAGRAM_CAPTION) return "caption";
  if ((caption.match(/#[\p{L}\p{N}_]+/gu) ?? []).length > 30) return "hashtags";
  if ((caption.match(/@[A-Za-z0-9._]+/g) ?? []).length > 20) return "mentions";
  return null;
}

/** Whether any picture's alternative text is too long. */
export function altTooLong(pictures: readonly Pick<FormPicture, "alt_text">[]): boolean {
  return pictures.some((p) => [...p.alt_text.trim()].length > MAX_ALT);
}

export type PictureBody = { media_id: string; alt_text?: string };

/** The pictures as the API takes them, in order; empty alternative text is left out. */
export function picturesBody(pictures: readonly FormPicture[]): PictureBody[] {
  return pictures.map((p) => (p.alt_text.trim() ? { media_id: p.media_id, alt_text: p.alt_text.trim() } : { media_id: p.media_id }));
}

/** Whether two lists of pictures say the same: the same pictures, order and alternative text. */
export function samePictures(a: readonly FormPicture[], b: readonly FormPicture[]): boolean {
  return a.length === b.length && a.every((p, i) => p.media_id === b[i]!.media_id && p.alt_text.trim() === b[i]!.alt_text.trim());
}

/** Where the web app serves a picture of the workspace's (the route sends the browser to a short-lived link). */
export function pictureSrc(locale: string, mediaId: string): string {
  return `/${locale}/app/posts/media/${mediaId}`;
}
