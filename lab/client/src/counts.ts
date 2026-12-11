// How many images and audio clips a message has, in words, as the strips and the status line say it.

/** How many images and clips a message or an output has, either absent for none. */
export interface MediaCounts {
  images?: number;
  clips?: number;
}

/** A count of images in words, such as "2 images". */
export const imagesText = (n: number): string => `${n} ${n === 1 ? "image" : "images"}`;

/** A count of clips in words, such as "1 clip". */
export const clipsText = (n: number): string => `${n} ${n === 1 ? "clip" : "clips"}`;

/** The counts of a message's images and clips in words, such as "2 images and 1 clip", empty for
 * none. */
export const mediaText = ({ images = 0, clips = 0 }: MediaCounts): string =>
  [images && imagesText(images), clips && clipsText(clips)].filter(Boolean).join(" and ");
