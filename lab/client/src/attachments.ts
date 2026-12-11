// The images a message carries: the limits the composer holds its attachments to, which are the
// service's own, and the two forms an image takes, a File in the composer and a base64 data URL in
// the API.
// See ../../chat/images.go

/** The media types a message's images may have, as the composer's `accept` takes them. */
export const IMAGE_TYPES = "image/png, image/jpeg, image/gif, image/webp";

/** The most images one message carries. */
export const MAX_IMAGES = 4;

/** The largest image a message carries, in bytes: 5 MiB. */
export const MAX_IMAGE_SIZE = 5 * 1024 * 1024;

/** `file` as a base64 data URL of its type; rejects naming the file when it can't be read, as one
 * removed since it was attached can't. */
export const dataURL = (file: File): Promise<string> =>
  new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result as string);
    reader.onerror = () =>
      reject(new Error(`${file.name} can't be read.`, { cause: reader.error }));
    reader.readAsDataURL(file);
  });

/** The images a message carried, `urls`, as files the composer attaches again, named by their
 * place, since a message keeps no file's name: image-1.png. */
export const imageFiles = (urls: readonly string[]): File[] =>
  urls.map((url, i) => {
    const [head = "", data = ""] = url.split(";base64,");
    const type = head.slice("data:".length);
    const bytes = Uint8Array.from(atob(data), (c) => c.charCodeAt(0));
    return new File([bytes], `image-${i + 1}.${type.slice("image/".length)}`, { type });
  });

/** A count of images in words, such as "2 images". */
export const imagesText = (n: number): string => `${n} ${n === 1 ? "image" : "images"}`;
