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
import type { MidjourneyLog } from '../types'

export interface DrawingImageItem {
  id: number
  imageUrl: string
  thumbnailUrl: string
  taskId: string
  prompt: string
  submitTime: number
}

const IMAGE_GENERATION_CONTENT_PATTERN =
  /^(\/api\/image-generations\/\d+\/content)(?:\?|$)/

export function buildDrawingThumbnailUrl(imageUrl: string): string {
  const trimmed = imageUrl.trim()
  if (!trimmed) return ''

  let pathname = trimmed
  let isAbsolute = false
  try {
    if (/^https?:\/\//i.test(trimmed)) {
      const parsed = new URL(trimmed)
      pathname = parsed.pathname
      isAbsolute = true
    }
  } catch {
    return trimmed
  }

  if (!IMAGE_GENERATION_CONTENT_PATTERN.test(pathname)) {
    return trimmed
  }

  if (isAbsolute) {
    try {
      const parsed = new URL(trimmed)
      parsed.searchParams.set('thumb', '1')
      return parsed.toString()
    } catch {
      return trimmed
    }
  }

  const [pathPart, queryPart = ''] = trimmed.split('?')
  const params = new URLSearchParams(queryPart)
  params.set('thumb', '1')
  return `${pathPart}?${params.toString()}`
}

export function extractDrawingImages(logs: MidjourneyLog[]): DrawingImageItem[] {
  const items: DrawingImageItem[] = []
  for (const log of logs) {
    const imageUrl = typeof log.image_url === 'string' ? log.image_url.trim() : ''
    if (!imageUrl) continue
    items.push({
      id: log.id,
      imageUrl,
      thumbnailUrl: buildDrawingThumbnailUrl(imageUrl),
      taskId: log.mj_id || '',
      prompt: log.prompt || log.prompt_en || '',
      submitTime: log.submit_time,
    })
  }
  return items
}
