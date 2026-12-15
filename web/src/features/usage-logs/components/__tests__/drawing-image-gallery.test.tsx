/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, expect, test } from 'vitest'

import zh from '@/i18n/locales/zh.json'

import {
  buildDrawingThumbnailUrl,
  extractDrawingImages,
} from '../../lib/drawing-images'
import type { MidjourneyLog } from '../../types'
import { DrawingImageGallery } from '../drawing-image-gallery'

afterEach(() => {
  cleanup()
})

function makeDrawingLog(overrides: Partial<MidjourneyLog> = {}): MidjourneyLog {
  return {
    id: 1,
    user_id: 1,
    channel_id: 1,
    quota: 100,
    code: 1,
    mj_id: 'mj-task-1',
    action: 'IMAGINE',
    submit_time: 1734160000000,
    progress: '100%',
    prompt: 'a cute cat',
    image_url: 'https://example.invalid/cat.png',
    status: 'SUCCESS',
    ...overrides,
  }
}

function createZhI18n() {
  const instance = createInstance()
  void instance.init({
    lng: 'zh',
    resources: { zh },
    interpolation: { escapeValue: false },
  })
  return instance
}

test('extractDrawingImages keeps only logs with non-empty image_url', () => {
  const logs: MidjourneyLog[] = [
    makeDrawingLog({ id: 1, image_url: 'https://example.invalid/1.png' }),
    makeDrawingLog({ id: 2, image_url: '' }),
    makeDrawingLog({ id: 3, image_url: '   ' }),
    makeDrawingLog({ id: 4, image_url: undefined }),
    makeDrawingLog({
      id: 5,
      mj_id: 'mj-task-5',
      prompt: '',
      prompt_en: 'sunset landscape',
      image_url: ' https://example.invalid/5.png ',
    }),
  ]

  const result = extractDrawingImages(logs)
  expect(result).toHaveLength(2)
  expect(result[0]).toMatchObject({
    id: 1,
    imageUrl: 'https://example.invalid/1.png',
  })
  expect(result[1]).toMatchObject({
    id: 5,
    imageUrl: 'https://example.invalid/5.png',
    prompt: 'sunset landscape',
  })
})

test('DrawingImageGallery renders only thumbnails and opens preview dialog on click', () => {
  const i18n = createZhI18n()
  const logs: MidjourneyLog[] = [
    makeDrawingLog({
      id: 1,
      mj_id: 'mj-1',
      prompt: 'first image',
      image_url: 'https://example.invalid/first.png',
    }),
    makeDrawingLog({
      id: 2,
      mj_id: 'mj-2',
      prompt: 'failed task',
      image_url: '',
      status: 'FAILURE',
    }),
    makeDrawingLog({
      id: 3,
      mj_id: 'mj-3',
      prompt: 'second image',
      image_url: 'https://example.invalid/second.png',
    }),
  ]

  render(
    <I18nextProvider i18n={i18n}>
      <DrawingImageGallery logs={logs} isLoading={false} />
    </I18nextProvider>
  )

  const imgs = screen.getAllByRole('img')
  expect(imgs).toHaveLength(2)
  expect(imgs[0]).toHaveAttribute('src', 'https://example.invalid/first.png')
  expect(imgs[1]).toHaveAttribute('src', 'https://example.invalid/second.png')

  fireEvent.click(screen.getByRole('button', { name: 'first image' }))
  expect(screen.getByText('https://example.invalid/first.png')).toBeTruthy()
})

test('DrawingImageGallery shows empty state when no logs have images', () => {
  const i18n = createZhI18n()
  render(
    <I18nextProvider i18n={i18n}>
      <DrawingImageGallery
        logs={[makeDrawingLog({ id: 1, image_url: '' })]}
        isLoading={false}
      />
    </I18nextProvider>
  )

  expect(screen.getByText('当前页暂无生成的图片')).toBeTruthy()
})

test('DrawingImageGallery loads thumb=1 in grid tiles and full original URL in preview dialog', () => {
  const i18n = createZhI18n()
  const originalUrl =
    '/api/image-generations/114780/content?expires=1797311779&signature=abc123'
  expect(buildDrawingThumbnailUrl(originalUrl)).toBe(
    '/api/image-generations/114780/content?expires=1797311779&signature=abc123&thumb=1'
  )
  expect(
    buildDrawingThumbnailUrl('https://cdn.example.invalid/external.png')
  ).toBe('https://cdn.example.invalid/external.png')

  render(
    <I18nextProvider i18n={i18n}>
      <DrawingImageGallery
        logs={[
          makeDrawingLog({
            id: 114780,
            mj_id: 'img-114780',
            prompt: 'high res artwork',
            image_url: originalUrl,
          }),
        ]}
        isLoading={false}
      />
    </I18nextProvider>
  )

  const tileImg = screen.getByRole('img', { name: 'high res artwork' })
  expect(tileImg).toHaveAttribute(
    'src',
    '/api/image-generations/114780/content?expires=1797311779&signature=abc123&thumb=1'
  )
  expect(tileImg).toHaveAttribute('loading', 'lazy')

  fireEvent.click(screen.getByRole('button', { name: 'high res artwork' }))
  expect(screen.getByText(originalUrl)).toBeTruthy()
})
