const videoExtensions = new Set(['.mp4', '.mov', '.webm', '.mkv', '.avi'])

/** Mirrors backend store.IsVideoFile for image vs video capability checks. */
export function isVideoFileName(pathOrName: string): boolean {
  const slash = Math.max(
    pathOrName.lastIndexOf('/'),
    pathOrName.lastIndexOf('\\')
  )
  const base = slash >= 0 ? pathOrName.slice(slash + 1) : pathOrName
  const dot = base.lastIndexOf('.')
  if (dot < 0) return false
  return videoExtensions.has(base.slice(dot).toLowerCase())
}

/** Reports whether an asset record satisfies MediaService.Transcode preconditions. */
export function isCompressibleAssetRecord(record: {
  trashed?: boolean
  missing?: boolean
  filePath?: string
  fileName?: string
}): boolean {
  return (
    !record.trashed &&
    !record.missing &&
    !isVideoFileName(record.filePath || record.fileName || '')
  )
}
