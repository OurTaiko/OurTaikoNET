import { describe, expect, it } from 'vitest'
import type { DanExam } from '../api/types'
import { fromExamRows, toExamRows, withoutSong, withSong } from './exam-rows'

const exams: DanExam[] = [
  { type: 'gauge', range: 'more', value: [100] },
  { type: 'bad', range: 'less', value: [[10, 5], null, [30]] },
]

describe('the conditions of each song', () => {
  it('go with their song when it is taken out', () => {
    const rows = toExamRows(exams, 3)
    const left = (index: number) => fromExamRows(withoutSong(rows, index), 2)
    expect(left(0)).toEqual([exams[0], { ...exams[1], value: [null, [30]] }])
    expect(left(1)).toEqual([exams[0], { ...exams[1], value: [[10, 5], [30]] }])
    expect(left(2)).toEqual([exams[0], { ...exams[1], value: [[10, 5], null] }])
  })

  it('start empty for a song that is added', () => {
    const rows = withSong(withoutSong(toExamRows(exams, 3), 0))
    expect(rows[1].values).toEqual([
      ['', ''],
      ['30', ''],
      ['', ''],
    ])
    expect(rows[0].values).toEqual([['100', '']])
  })
})
