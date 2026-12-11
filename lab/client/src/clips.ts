// An audio file as the clip a message carries, the one form the service takes: a WAV of a 44-byte
// header, then at most five minutes of 16 kHz mono 16-bit PCM. A file already in that form goes as
// it is, byte for byte. Any other is decoded, resampled, and mixed down by the browser's Web Audio,
// off the page's thread, and its samples written here a minute's worth at a time, so the page keeps
// answering. A file's duration is read from a media element before it is decoded, so one stated to
// run a second or more past the limit is refused with none of its samples held; that second is room
// for an encoder's padding, and the samples decoded settle the rest. A stream that states no
// duration, as a browser's own recording doesn't, gives it once the element seeks past its end.
// See ../../chat/media.go

/** The media type a clip is sent as. */
export const CLIP_TYPE = "audio/wav";

/** The longest clip a message carries, in seconds: 5 minutes. */
export const MAX_CLIP_SECONDS = 300;

const RATE = 16000;
const HEAD_BYTES = 44;
const SAMPLE_BYTES = 2;
const MINUTE = 60 * RATE;

const wavHead = (held: number): Uint8Array<ArrayBuffer> => {
  const view = new DataView(new ArrayBuffer(HEAD_BYTES));
  const tag = (at: number, text: string) =>
    [...text].forEach((c, i) => view.setUint8(at + i, c.charCodeAt(0)));
  tag(0, "RIFF");
  view.setUint32(4, HEAD_BYTES - 8 + held, true);
  tag(8, "WAVEfmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, RATE, true);
  view.setUint32(28, RATE * SAMPLE_BYTES, true);
  view.setUint16(32, SAMPLE_BYTES, true);
  view.setUint16(34, 8 * SAMPLE_BYTES, true);
  tag(36, "data");
  view.setUint32(40, held, true);
  return new Uint8Array(view.buffer);
};

const isClip = (head: Uint8Array, size: number): boolean => {
  const held = size - HEAD_BYTES;
  return held % SAMPLE_BYTES === 0 && wavHead(held).every((byte, i) => byte === head[i]);
};

const unreadable = (file: File, cause: unknown): Error =>
  new Error(`${file.name} can't be read.`, { cause });

const tooLong = (file: File): Error => new Error(`${file.name} is longer than 5 minutes.`);

const silent = (file: File): Error => new Error(`${file.name} holds no sound.`);

const undecodable = (file: File, cause?: unknown): Error =>
  new Error(`${file.name} can't be decoded as audio.`, { cause });

const read = (file: File, part: Blob = file): Promise<ArrayBuffer> =>
  part.arrayBuffer().catch((cause: unknown) => {
    throw unreadable(file, cause);
  });

const settles = (media: HTMLMediaElement, ...events: string[]): Promise<boolean> =>
  new Promise((resolve) => {
    for (const event of events) {
      media.addEventListener(event, () => resolve(true), { once: true });
    }
    media.addEventListener("error", () => resolve(false), { once: true });
  });

const probe = async (file: File): Promise<{ seconds: number; pictures: boolean }> => {
  const media = document.createElement("video");
  const url = URL.createObjectURL(file);
  try {
    media.preload = "metadata";
    media.src = url;
    if (!(await settles(media, "loadedmetadata"))) throw undecodable(file, media.error);
    if (media.duration === Infinity) {
      media.currentTime = Number.MAX_SAFE_INTEGER;
      await settles(media, "durationchange", "seeked");
    }
    return { seconds: media.duration, pictures: media.videoWidth > 0 };
  } finally {
    media.removeAttribute("src");
    media.load();
    URL.revokeObjectURL(url);
  }
};

const mixedDown = async (sound: AudioBuffer): Promise<Float32Array> => {
  const mix = new OfflineAudioContext(1, sound.length, RATE);
  const source = new AudioBufferSourceNode(mix, { buffer: sound });
  source.connect(mix.destination);
  source.start();
  return (await mix.startRendering()).getChannelData(0);
};

const pcm = (samples: Float32Array): ArrayBuffer => {
  const view = new DataView(new ArrayBuffer(samples.length * SAMPLE_BYTES));
  samples.forEach((sample, i) => {
    const level = Math.max(-0x8000, Math.min(0x7fff, Math.round(sample * 0x8000)));
    view.setInt16(i * SAMPLE_BYTES, level, true);
  });
  return view.buffer;
};

/** `file`, an audio file, as the clip the service takes, under its own name; a file already in that
 * form keeps its bytes. Rejects naming the file, with the reason, when it can't be read or decoded,
 * holds no sound, or is longer than five minutes, and with `signal`'s reason once it aborts. */
export async function toClip(file: File, signal?: AbortSignal): Promise<File> {
  const head = new Uint8Array(await read(file, file.slice(0, HEAD_BYTES)));
  if (file.size <= HEAD_BYTES) throw silent(file);
  if (isClip(head, file.size)) {
    if (file.size - HEAD_BYTES > MAX_CLIP_SECONDS * RATE * SAMPLE_BYTES) throw tooLong(file);
    return new File([file], file.name, { type: CLIP_TYPE });
  }

  const { seconds, pictures } = await probe(file);
  if (Number.isFinite(seconds) && seconds >= MAX_CLIP_SECONDS + 1) throw tooLong(file);
  signal?.throwIfAborted();
  const bytes = await read(file);
  let sound: AudioBuffer;
  try {
    sound = await new OfflineAudioContext(1, 1, RATE).decodeAudioData(bytes);
  } catch (cause) {
    throw pictures ? silent(file) : undecodable(file, cause);
  }
  if (sound.length === 0) throw silent(file);
  if (sound.length > MAX_CLIP_SECONDS * RATE) throw tooLong(file);
  signal?.throwIfAborted();

  const samples = await mixedDown(sound);
  const minutes: ArrayBuffer[] = [];
  for (let at = 0; at < samples.length; at += MINUTE) {
    minutes.push(pcm(samples.subarray(at, at + MINUTE)));
    await new Promise((resolve) => setTimeout(resolve));
    signal?.throwIfAborted();
  }
  const held = samples.length * SAMPLE_BYTES;
  return new File([wavHead(held), ...minutes], file.name, { type: CLIP_TYPE });
}
