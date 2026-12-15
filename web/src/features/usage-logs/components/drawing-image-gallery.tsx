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
import { ImageIcon, ImageOff } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Skeleton } from '@/components/ui/skeleton'
import { formatTimestampToDate } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  extractDrawingImages,
  type DrawingImageItem,
} from '../lib/drawing-images'
import type { MidjourneyLog } from '../types'
import { ImageDialog } from './dialogs/image-dialog'

interface ThumbnailTileProps {
  item: DrawingImageItem
  onSelect: (item: DrawingImageItem) => void
}

function ThumbnailTile({ item, onSelect }: ThumbnailTileProps) {
  const { t } = useTranslation()
  const [loaded, setLoaded] = useState(false)
  const [failed, setFailed] = useState(false)
  const [useOriginalFallback, setUseOriginalFallback] = useState(false)
  const displaySrc = useOriginalFallback ? item.imageUrl : item.thumbnailUrl

  let title = t('Click to view image')
  if (item.prompt) {
    title = item.prompt
  } else if (item.taskId) {
    title = `${t('Task ID:')} ${item.taskId}`
  }

  return (
    <button
      type='button'
      onClick={() => onSelect(item)}
      title={title}
      aria-label={title}
      className='group border-border/70 bg-muted/40 focus-visible:ring-ring relative aspect-square w-full overflow-hidden rounded-lg border text-left transition-shadow hover:shadow-md focus-visible:ring-2 focus-visible:outline-none'
    >
      {!loaded && !failed && (
        <Skeleton className='absolute inset-0 h-full w-full rounded-none' />
      )}
      {failed ? (
        <div className='text-muted-foreground flex h-full w-full flex-col items-center justify-center gap-1 p-2 text-center'>
          <ImageOff className='size-5 opacity-60' />
          <span className='text-[11px]'>{t('Failed to load image')}</span>
        </div>
      ) : (
        <img
          src={displaySrc}
          alt={item.prompt || item.taskId || t('Generated image')}
          loading='lazy'
          decoding='async'
          onLoad={() => setLoaded(true)}
          onError={() => {
            if (!useOriginalFallback && item.thumbnailUrl !== item.imageUrl) {
              setUseOriginalFallback(true)
              return
            }
            setFailed(true)
          }}
          className={cn(
            'h-full w-full object-cover transition-transform duration-200 group-hover:scale-105',
            loaded ? 'opacity-100' : 'opacity-0'
          )}
        />
      )}
      {item.submitTime > 0 && (
        <div className='pointer-events-none absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/65 via-black/25 to-transparent px-2 py-1.5 opacity-0 transition-opacity duration-150 group-hover:opacity-100'>
          <span className='block truncate font-mono text-[10px] text-white/90 tabular-nums'>
            {formatTimestampToDate(item.submitTime, 'milliseconds')}
          </span>
        </div>
      )}
    </button>
  )
}

interface DrawingImageGalleryProps {
  logs: MidjourneyLog[]
  isLoading: boolean
  isFetching?: boolean
}

const SKELETON_COUNT = 12

export function DrawingImageGallery({
  logs,
  isLoading,
  isFetching,
}: DrawingImageGalleryProps) {
  const { t } = useTranslation()
  const [selected, setSelected] = useState<DrawingImageItem | null>(null)
  const images = useMemo(() => extractDrawingImages(logs), [logs])

  if (isLoading) {
    return (
      <div className='grid grid-cols-2 gap-2.5 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-8'>
        {Array.from({ length: SKELETON_COUNT }, (_, idx) => (
          <Skeleton
            key={`drawing-gallery-skeleton-${idx}`}
            className='aspect-square w-full rounded-lg'
          />
        ))}
      </div>
    )
  }

  if (images.length === 0) {
    return (
      <div className='border-border/70 bg-card/40 flex min-h-[240px] flex-col items-center justify-center gap-2 rounded-lg border p-8 text-center'>
        <ImageIcon className='text-muted-foreground/60 size-8' />
        <p className='text-foreground text-sm font-medium'>
          {t('No generated images on this page')}
        </p>
        <p className='text-muted-foreground text-xs'>
          {t('Only drawing logs with generated images are shown in image mode.')}
        </p>
      </div>
    )
  }

  return (
    <>
      <div
        className={cn(
          'grid grid-cols-2 gap-2.5 transition-opacity duration-150 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 2xl:grid-cols-8',
          isFetching && 'pointer-events-none opacity-60'
        )}
      >
        {images.map((item) => (
          <ThumbnailTile
            key={`${item.id}-${item.imageUrl}`}
            item={item}
            onSelect={setSelected}
          />
        ))}
      </div>

      {selected && (
        <ImageDialog
          key={`${selected.id}-${selected.imageUrl}`}
          imageUrl={selected.imageUrl}
          taskId={selected.taskId || undefined}
          open
          onOpenChange={(open) => {
            if (!open) setSelected(null)
          }}
        />
      )}
    </>
  )
}
