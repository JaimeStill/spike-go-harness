// The images and audio clips a message carries: the limits the composer holds its attachments to,
// and the two forms each takes, a File in the composer and a base64 data URL in the API. The
// images' types and size, and the four files in all, are the service's own limits. A clip's size is
// the picked file's, which is converted before it is sent (clips.ts).
// See ../../chat/media.go

import { toClip } from "./clips.ts";
import type { Message } from "./services/api.ts";

/** The media types a message's images and audio files may have, as the composer's `accept` takes
 * them. */
export const MEDIA_TYPES = "image/png, image/jpeg, image/gif, image/webp, audio/*";

/** The most images and clips one message carries in all. */
export const MAX_MEDIA = 4;

/** The largest image a message carries, in bytes: 5 MiB. */
export const MAX_IMAGE_SIZE = 5 * 1024 * 1024;

/** The largest file picked of each media type that has a limit of its own, in bytes: for audio
 * 200 MB, over the 172.8 MB of five minutes in the largest common recording, a 96 kHz 24-bit stereo
 * WAV, so a clip short enough to send is refused for its length alone, and a file too large to
 * decode in memory is refused unread. */
export const MAX_FILE_SIZES: Readonly<Record<string, number>> = { "audio/*": 200_000_000 };

/** The images and clips a message carries, each a base64 data URL. */
export type Media = Required<Pick<Message, "images" | "clips">>;

/** Whether `file` is sent as a clip, an audio file. */
export const isAudio = (file: File): boolean => file.type.startsWith("audio/");

const dataURL = (file: File): Promise<string> =>
  new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result as string);
    reader.onerror = () =>
      reject(new Error(`${file.name} can't be read.`, { cause: reader.error }));
    reader.readAsDataURL(file);
  });

/** `files` as a message carries them, each audio file converted to a clip, one at a time, so the
 * samples of one alone are held. Rejects naming every file that can't be sent, each with its
 * reason, and with `signal`'s reason once it aborts. */
export async function readMedia(files: readonly File[], signal?: AbortSignal): Promise<Media> {
  const media: Media = { images: [], clips: [] };
  const refusals: string[] = [];
  for (const file of files) {
    const [kept, sent] = isAudio(file)
      ? [media.clips, toClip(file, signal)]
      : [media.images, Promise.resolve(file)];
    try {
      kept.push(await dataURL(await sent));
    } catch (error) {
      signal?.throwIfAborted();
      refusals.push((error as Error).message);
    }
  }
  if (refusals.length) throw new Error(refusals.join(" "));
  return media;
}

const restored = (name: string, urls: readonly string[]): File[] =>
  urls.map((url, i) => {
    const [head = "", data = ""] = url.split(";base64,");
    const type = head.slice("data:".length);
    const decoded = atob(data);
    const bytes = new Uint8Array(decoded.length);
    for (let at = 0; at < bytes.length; at += 1) bytes[at] = decoded.charCodeAt(at);
    return new File([bytes], `${name}-${i + 1}.${type.slice(type.indexOf("/") + 1)}`, { type });
  });

/** The images and clips `messages` carried as files the composer attaches again, the images first,
 * named by their place, since a message keeps no file's name: image-1.png, clip-1.wav. */
export const mediaFiles = (messages: readonly Message[]): File[] => [
  ...restored(
    "image",
    messages.flatMap(({ images = [] }) => images),
  ),
  ...restored(
    "clip",
    messages.flatMap(({ clips = [] }) => clips),
  ),
];
