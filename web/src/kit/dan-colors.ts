// The dan box colours of the Nijiiro skin's dan_select/box/folder, which the game draws the
// course's box, its yellow board and its loading plaque with. The skin's 1 is the same wood
// as 0, so it is not offered (the backend refuses it too).
export const danColors = [
  { value: 0, name: 'wood', hex: '#FCCB73' },
  { value: 2, name: 'blue', hex: '#47A7B8' },
  { value: 3, name: 'red', hex: '#F15134' },
  { value: 4, name: 'silver', hex: '#D9DEE5' },
  { value: 5, name: 'gold', hex: '#DCC15F' },
  { value: 6, name: 'green', hex: '#499875' },
] as const

/** A course's colour as the pages draw it; wood for one the skin has no box of. */
export const danHex = (color: number) =>
  (danColors.find((c) => c.value === color) ?? danColors[0]).hex
