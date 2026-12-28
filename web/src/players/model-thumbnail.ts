import { playerAssets } from '@sitekit/chart-player-assets'

// The picture that stands for a model in a list. The model itself is a 3D file of megabytes, which
// a list cannot fetch for each of its cards and the server cannot draw. So it is drawn once, here,
// by the browser that uploads the file, with the code that plays it, and sent along.

/** As the server keeps it at most (cover.ThumbnailSize), which is sharp on a card of the lists. */
const width = 640
const height = 480

/**
 * Draws a model's picture: their face, from a step further back than the chart player's view of it,
 * which cuts off a hat. Null draws the person who comes with the player, whose picture is a file of
 * the site (assets/built-in-person.webp). Rejects where there is no WebGL or the model cannot be used.
 */
export async function drawThumbnail(person: Blob | null): Promise<Blob> {
  const { createHands } = await import('otview/hands')
  const lent = person ? URL.createObjectURL(person) : null
  // The hands play without a model they cannot use; a picture of who stands in is worth nothing.
  let failure: unknown = null
  try {
    const hands = await createHands({
      assets: playerAssets(),
      person: lent ? { urls: [lent] } : null,
      onPersonFailed: (error) => {
        failure = error ?? new Error('The model cannot be used')
      },
    })
    try {
      if (failure) throw failure
      hands.resize(width, height)
      hands.play([])
      hands.setView('face', false)
      hands.moveCamera?.({ forward: -0.2, up: 0.03 })
      hands.draw(0, null)
      return await imageOf(hands.canvas)
    } finally {
      hands.dispose()
    }
  } finally {
    if (lent) URL.revokeObjectURL(lent)
  }
}

/** What a canvas shows now; a WebGL one forgets it soon. A browser that writes no WebP gives a PNG. */
function imageOf(canvas: HTMLCanvasElement): Promise<Blob> {
  const copy = document.createElement('canvas')
  copy.width = width
  copy.height = height
  copy.getContext('2d')?.drawImage(canvas, 0, 0, width, height)
  return new Promise((resolve, reject) =>
    copy.toBlob(
      (image) => (image ? resolve(image) : reject(new Error('The picture cannot be written'))),
      'image/webp',
      0.9,
    ),
  )
}

/**
 * The form that uploads a model's file, with its picture. Where none can be drawn it goes without:
 * the server says what is wrong with a file, and a figure stands for a model that has no picture.
 */
export async function modelForm(file: File, fields: Record<string, string>): Promise<FormData> {
  const form = new FormData()
  form.set('model', file)
  for (const [name, value] of Object.entries(fields)) form.set(name, value)
  const picture = await drawThumbnail(file).catch(() => null)
  if (picture) form.set('thumbnail', picture, 'thumbnail')
  return form
}
