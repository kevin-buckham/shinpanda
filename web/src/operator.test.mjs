import test from 'node:test'
import assert from 'node:assert/strict'
import {
  formatInitials,
  shouldRequireOperator,
  formatClock,
  parseDurationInput,
} from './operator.mjs'

test('formatInitials handles full names, short initials, and CJK', () => {
  assert.equal(formatInitials('Kevin Buckham'), 'KB')
  assert.equal(formatInitials('A. M. Sato'), 'AS')
  assert.equal(formatInitials('kb'), 'KB')
  assert.equal(formatInitials('山田 太郎'), '山太')
  assert.equal(formatInitials(''), '')
})

test('shouldRequireOperator respects policy modes', () => {
  assert.equal(shouldRequireOperator('none', false), false)
  assert.equal(shouldRequireOperator('none', true), false)
  assert.equal(shouldRequireOperator('corrections', false), false)
  assert.equal(shouldRequireOperator('corrections', true), true)
  assert.equal(shouldRequireOperator('all', false), true)
  assert.equal(shouldRequireOperator('all', true), true)
})

test('formatClock and parseDurationInput handle mm:ss and raw seconds', () => {
  assert.equal(formatClock(180), '3:00')
  assert.equal(formatClock(65), '1:05')
  assert.equal(formatClock(0), '0:00')
  assert.equal(parseDurationInput('3:00'), 180)
  assert.equal(parseDurationInput('2:30'), 150)
  assert.equal(parseDurationInput('180'), 180)
  assert.equal(parseDurationInput('2:60'), null)
  assert.equal(parseDurationInput('0:00'), null)
  assert.equal(parseDurationInput('abc'), null)
})
