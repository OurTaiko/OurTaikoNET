/** How long a chart's preview may be, in seconds, wherever in the audio it stands. */
export const maxPreview = 1215

/** Whether a preview of the seconds typed is over that length. */
export const previewTooLong = (start: string, end: string) =>
  Number(end) - Number(start) > maxPreview

/** Whether the seconds typed are a preview the server takes; without a duration, the audio's is not known yet. */
export function validPreviewRange(start: string, end: string, duration?: number | null) {
  const from = Number(start),
    to = Number(end)
  return (
    !!start.trim() &&
    !!end.trim() &&
    Number.isFinite(from) &&
    Number.isFinite(to) &&
    from >= 0 &&
    (duration == null || from < duration) &&
    to > from &&
    !previewTooLong(start, end)
  )
}
