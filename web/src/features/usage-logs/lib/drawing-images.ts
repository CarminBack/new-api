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
  taskId: string
  prompt: string
  submitTime: number
}

export function extractDrawingImages(logs: MidjourneyLog[]): DrawingImageItem[] {
  const items: DrawingImageItem[] = []
  for (const log of logs) {
    const imageUrl = typeof log.image_url === 'string' ? log.image_url.trim() : ''
    if (!imageUrl) continue
    items.push({
      id: log.id,
      imageUrl,
      taskId: log.mj_id || '',
      prompt: log.prompt || log.prompt_en || '',
      submitTime: log.submit_time,
    })
  }
  return items
}
