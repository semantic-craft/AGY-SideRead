import assert from 'node:assert/strict'
import { test } from 'node:test'
import { filterTOC } from '../src/tree.ts'

const toc = [
  { id: 'a', title: '第一章', children: [
    { id: 'b', title: '前言' },
    { id: 'c', title: '讨论', children: [{ id: 'd', title: 'API 用例' }] },
  ] },
  { id: 'e', title: '第二章' },
]

test('TOC matches retain only the ancestor path and expand every visible branch', () => {
  const { items, branches } = filterTOC(toc, '  api ')
  assert.deepEqual(items, [{ ...toc[0], children: [toc[0].children[1]] }])
  assert.deepEqual(new Set(branches), new Set(['a', 'c']))
  assert.equal(toc[0].children.length, 2)
})

test('matching a parent reveals its subtree, clearing a filter restores the original tree', () => {
  const result = filterTOC(toc, '第一章')
  assert.deepEqual(result.items, [toc[0]])
  assert.deepEqual(new Set(result.branches), new Set(['a', 'c']))
  assert.deepEqual(filterTOC(toc, '无此章节').items, [])
  assert.deepEqual(filterTOC(toc, '   '), { items: toc, branches: [], filtering: false })
})
