export const audioUploadLimit = 12 * 1024 * 1024

const mediaTypes: Record<string, string> = { wav: 'audio/wav', mp3: 'audio/mpeg', flac: 'audio/flac', ogg: 'audio/ogg', oga: 'audio/ogg', opus: 'audio/ogg' }

export function audioUploadType(file: File | null, compressed: boolean): string | undefined {
  const extension = file?.name.split('.').pop()?.toLowerCase() ?? ''
  if (Object.hasOwn(mediaTypes, extension) && (compressed || extension === 'wav')) return mediaTypes[extension]
}
