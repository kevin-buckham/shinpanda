import test from 'node:test'
import assert from 'node:assert/strict'
import { markSymbol, projectScoreline } from './scoreline.mjs'

test('projectScoreline circles match first ippon (AJKF senko) by default', () => {
  const s = projectScoreline([
    { side: 'red', type: 'men', origin: '1' },
    { side: 'white', type: 'kote', origin: '2' },
    { side: 'red', type: 'do', origin: '3' },
  ])
  assert.deepEqual(
    s.red.points.map((p) => [p.type, p.first]),
    [
      ['men', true],
      ['do', false],
    ],
  )
  assert.deepEqual(
    s.white.points.map((p) => [p.type, p.first]),
    [['kote', false]],
  )
})

test('projectScoreline supports per-side first point circling', () => {
  const s = projectScoreline(
    [
      { side: 'white', type: 'kote', origin: '1' },
      { side: 'red', type: 'men', origin: '2' },
    ],
    'per-side',
  )
  assert.equal(s.white.points[0].first, true)
  assert.equal(s.red.points[0].first, true)
})

test('torikeshi shifts the circled first point to the next valid ippon', () => {
  const s = projectScoreline([
    { side: 'red', type: 'men', origin: '1', torikeshi: true },
    { side: 'red', type: 'kote', origin: '2' },
  ])
  assert.equal(s.red.points.length, 1)
  assert.equal(s.red.points[0].type, 'kote')
  assert.equal(s.red.points[0].first, true)
})

test('paired hansoku clears triangle and awards opponent penalty ippon in order', () => {
  const single = projectScoreline([{ side: 'white', type: 'hansoku', origin: '1' }])
  assert.equal(single.white.outstandingHansoku, true)
  assert.equal(single.red.points.length, 0)

  const paired = projectScoreline([
    { side: 'white', type: 'hansoku', origin: '1' },
    { side: 'white', type: 'hansoku', origin: '2' },
    { side: 'white', type: 'hansoku', origin: '3' },
  ])
  assert.equal(paired.white.outstandingHansoku, true)
  assert.equal(paired.white.totalHansoku, 3)
  assert.equal(paired.red.points.length, 1)
  assert.equal(paired.red.points[0].type, 'penalty')
  assert.equal(paired.red.points[0].first, true)
})

test('encho marks flag subsequent points and expose kana symbols', () => {
  const s = projectScoreline([
    { side: 'red', type: 'men', origin: '1' },
    { side: 'white', type: 'do', origin: '2' },
    { side: '', type: 'encho', origin: '3' },
    { side: 'white', type: 'kote', origin: '4' },
  ])
  assert.equal(s.enchoCount, 1)
  assert.equal(s.white.points[0].encho, false)
  assert.equal(s.white.points[1].encho, true)
  assert.equal(markSymbol('men', 'latin'), 'M')
  assert.equal(markSymbol('men', 'kana'), 'メ')
  assert.equal(markSymbol('penalty', 'latin'), 'H')
  assert.equal(markSymbol('penalty', 'kana'), '反')
})
