import test from 'node:test'
import assert from 'node:assert/strict'
import { compactCompetitorName, formatBoutContext } from './bout-label.mjs'

test('formatBoutContext removes duplicate group/stage while keeping Consolation', () => {
  assert.equal(
    formatBoutContext({
      matchCode: 'A-1',
      group: 'Adults',
      stage: 'Adults',
      label: 'Opening pair 1',
    }),
    'A-1 · Adults · Opening pair 1',
  )
  assert.equal(
    formatBoutContext({
      matchCode: 'A-4',
      group: 'Adults',
      stage: 'Consolation',
      label: 'Semifinal 2',
    }),
    'A-4 · Adults · Consolation · Semifinal 2',
  )
  assert.equal(
    formatBoutContext(
      {
        matchCode: 'J-1',
        group: 'Juniors',
        stage: 'Juniors',
        label: 'Bout 1',
      },
      { includeCode: false },
    ),
    'Juniors · Bout 1',
  )
})

test('compactCompetitorName shortens duplicate labels without losing dojo or #N', () => {
  assert.deepEqual(
    compactCompetitorName('Sam Lee · Juniors · UVIC · #1', 'Juniors'),
    { name: 'Sam Lee (#1)', detail: 'UVIC' },
  )
  assert.deepEqual(
    compactCompetitorName('Sam Lee · Juniors · SFU', 'Juniors'),
    { name: 'Sam Lee', detail: 'SFU' },
  )
  assert.deepEqual(compactCompetitorName('Kenji Takahashi', 'Adults'), {
    name: 'Kenji Takahashi',
    detail: '',
  })
})
