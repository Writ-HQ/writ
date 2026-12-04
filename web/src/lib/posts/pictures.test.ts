import { describe, expect, it } from "vitest";

import {
  captionOf,
  fromMedia,
  instagramProblem,
  instagramRatioOk,
  MAX_PICTURE_BYTES,
  MAX_PICTURES,
  move,
  pictureKind,
  picturesBody,
  pictureSrc,
  samePictures,
  toFormPictures,
  uploadProblem,
} from "./pictures";

// Pictures on posts (decision 0034). Fictional pictures, by their sizes.

const jpeg = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 0, 0x10]);
const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0]);
const gif = new TextEncoder().encode("GIF89a");
const csv = new TextEncoder().encode("first,last\n");

describe("a picture's type", () => {
  it("is read from its first bytes, not its name", () => {
    expect(pictureKind(jpeg)).toBe("jpeg");
    expect(pictureKind(png)).toBe("png");
    expect(pictureKind(gif)).toBeNull();
    expect(pictureKind(csv)).toBeNull();
    expect(pictureKind(png.subarray(0, 4))).toBeNull();
    expect(pictureKind(new Uint8Array())).toBeNull();
  });

  it("is refused before uploading when it can't be taken", () => {
    expect(uploadProblem(1000, jpeg, 0)).toBeNull();
    expect(uploadProblem(MAX_PICTURE_BYTES, png, 9)).toBeNull();
    expect(uploadProblem(MAX_PICTURE_BYTES + 1, jpeg, 0)).toBe("too_large");
    expect(uploadProblem(0, jpeg, 0)).toBe("empty");
    expect(uploadProblem(1000, gif, 0)).toBe("not_picture");
    expect(uploadProblem(1000, jpeg, MAX_PICTURES)).toBe("too_many");
  });
});

describe("the post's pictures", () => {
  const a = { media_id: "m1", alt_text: "The front door", width: 1080, height: 1080 };
  const b = { media_id: "m2", alt_text: "", width: 1080, height: 1350 };
  const c = { media_id: "m3", alt_text: "", width: 1080, height: 566 };

  it("are put in order", () => {
    expect(move([a, b, c], 0, 2).map((p) => p.media_id)).toEqual(["m2", "m3", "m1"]);
    expect(move([a, b, c], 2, 1).map((p) => p.media_id)).toEqual(["m1", "m3", "m2"]);
    expect(move([a, b, c], 0, -1).map((p) => p.media_id)).toEqual(["m1", "m2", "m3"]);
    expect(move([a, b, c], 3, 0).map((p) => p.media_id)).toEqual(["m1", "m2", "m3"]);
  });

  it("go to the API in order, without empty descriptions", () => {
    expect(picturesBody([{ ...a, alt_text: "  The front door " }, b])).toEqual([{ media_id: "m1", alt_text: "The front door" }, { media_id: "m2" }]);
  });

  it("are the same when nothing that is sent changed", () => {
    expect(samePictures([a, b], [{ ...a, alt_text: "The front door " }, b])).toBe(true);
    expect(samePictures([a, b], [b, a])).toBe(false);
    expect(samePictures([a], [a, b])).toBe(false);
    expect(samePictures([a], [{ ...a, alt_text: "Another" }])).toBe(false);
  });

  it("come from the API and from an upload", () => {
    expect(toFormPictures([{ media_id: "m1", alt_text: null, width: 10, height: 20 }])).toEqual([{ media_id: "m1", alt_text: "", width: 10, height: 20 }]);
    expect(toFormPictures(undefined)).toEqual([]);
    expect(fromMedia({ id: "m9", width: 30, height: 40 })).toEqual({ media_id: "m9", alt_text: "", width: 30, height: 40 });
  });

  it("are shown through the web app's own route", () => {
    expect(pictureSrc("fr", "m1")).toBe("/fr/app/posts/media/m1");
  });
});

describe("Instagram's rules", () => {
  it("take pictures from 4:5 to 1.91:1", () => {
    expect(instagramRatioOk({ width: 1080, height: 1350 })).toBe(true);
    expect(instagramRatioOk({ width: 1080, height: 566 })).toBe(true);
    expect(instagramRatioOk({ width: 1080, height: 1080 })).toBe(true);
    expect(instagramRatioOk({ width: 1000, height: 1400 })).toBe(false);
    expect(instagramRatioOk({ width: 2000, height: 1000 })).toBe(false);
  });

  it("need a picture, and a caption that fits", () => {
    const square = { width: 1080, height: 1080 };
    expect(instagramProblem([], "Hi", "")).toBe("noPicture");
    expect(instagramProblem([square], "Hi", "")).toBeNull();
    expect(instagramProblem([square, { width: 400, height: 1200 }], "Hi", "")).toBe("ratio");
    expect(instagramProblem([square], "a".repeat(2200), "")).toBeNull();
    expect(instagramProblem([square], "a".repeat(2190), "https://example.ca")).toBe("caption");
    expect(instagramProblem([square], "#tag ".repeat(31), "")).toBe("hashtags");
    expect(instagramProblem([square], "@someone ".repeat(21), "")).toBe("mentions");
  });

  it("put the link at the end of the caption", () => {
    expect(captionOf("Office hours", " https://example.ca ")).toBe("Office hours\n\nhttps://example.ca");
    expect(captionOf("Office hours", "")).toBe("Office hours");
  });
});
