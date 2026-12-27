// The conditions of a 段位 course as its editor holds them: the numbers as typed, one line for the
// whole course or one for each of its songs.
import type { DanExam } from '../api/types'

export type ExamRow = {
  type: DanExam['type']
  range: 'more' | 'less'
  perSong: boolean
  values: string[][]
}

export function toExamRows(exams: DanExam[], songs: number): ExamRow[] {
  return exams.map((exam) => {
    const perSong = Array.isArray(exam.value[0]) || exam.value[0] === null
    const line = (v: number[] | null) =>
      v ? [String(v[0]), v.length > 1 ? String(v[1]) : ''] : ['', '']
    return {
      type: exam.type,
      range: exam.range,
      perSong,
      values: perSong
        ? Array.from({ length: songs }, (_, i) =>
            line((exam.value as (number[] | null)[])[i] ?? null),
          )
        : [line(exam.value as number[])],
    }
  })
}

export function fromExamRows(rows: ExamRow[], songs: number): DanExam[] {
  const line = ([red, gold]: string[]) =>
    red.trim() === '' ? null : gold.trim() === '' ? [Number(red)] : [Number(red), Number(gold)]
  return rows.map((row) => ({
    type: row.type,
    range: row.range,
    value: row.perSong
      ? Array.from({ length: songs }, (_, i) => line(row.values[i] ?? ['', '']))
      : (line(row.values[0]) ?? []),
  }))
}

/** With one more song, whose own lines are to be written. */
export const withSong = (rows: ExamRow[]): ExamRow[] =>
  rows.map((row) => (row.perSong ? { ...row, values: [...row.values, ['', '']] } : row))

/** Without the song at `index`: its lines go with it, and the others stay with their songs. */
export const withoutSong = (rows: ExamRow[], index: number): ExamRow[] =>
  rows.map((row) =>
    row.perSong ? { ...row, values: row.values.filter((_, i) => i !== index) } : row,
  )
