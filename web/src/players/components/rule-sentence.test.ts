import { expect, it } from 'vitest'
import { blankRule, conditionOf, ruleFormOfCondition } from './rule-sentence'

const chart = { ...blankRule, chart: { id: 'c', name: 'Song' } }

it('asks for the courses chosen, and for none when any course counts', () => {
  expect(conditionOf(chart, {}).condition).toEqual({
    kind: 'chart_clear',
    source: 'fanmade',
    chartId: 'c',
    clear: 1,
  })
  // Oni without Edit: the one course, not it and every higher one.
  expect(conditionOf({ ...chart, courses: ['Oni'] }, {}).condition?.courses).toEqual(['Oni'])
  expect(conditionOf({ ...chart, courses: ['Easy', 'Edit'] }, {}).condition?.courses).toEqual([
    'Easy',
    'Edit',
  ])
  // Every course is any course.
  expect(
    conditionOf({ ...chart, courses: ['Easy', 'Normal', 'Hard', 'Oni', 'Edit'] }, {}).condition,
  ).not.toHaveProperty('courses')
  // Only a chart or a category rule has courses.
  expect(conditionOf({ ...blankRule, kind: 'site_login', courses: ['Oni'] }, {}).condition).toEqual(
    { kind: 'site_login' },
  )
})

it('fills the form with the courses of an earlier grant, from the lowest', () => {
  const again = (courses?: string[] | null) =>
    ruleFormOfCondition({
      kind: 'chart_clear',
      source: 'official',
      chartId: 'c',
      clear: 2,
      courses,
    }).courses
  expect(again(['Edit', 'Oni'])).toEqual(['Oni', 'Edit'])
  expect(again([])).toEqual([])
  expect(again(null)).toEqual([])
  expect(again()).toEqual([])
})

it('asks for a 段位 course by its ID alone, whichever sources its songs are of', () => {
  const dan = {
    ...blankRule,
    kind: 'dan_clear' as const,
    dan: { id: 'd', name: '十段' },
    clear: '3',
  }
  expect(conditionOf(dan, {}).condition).toEqual({ kind: 'dan_clear', danId: 'd', clear: 3 })
})
