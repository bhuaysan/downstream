// Column spans in the editor grid (FieldGrid in editorGrid.tsx).
export const span = {
  /** Half a row when narrow, a third when wide. */
  half: 'col-span-1 @min-[40rem]:col-span-2',
  third: 'col-span-2',
  wideHalf: 'col-span-2 @min-[40rem]:col-span-3',
  twoThirds: 'col-span-2 @min-[40rem]:col-span-4',
  full: 'col-span-2 @min-[40rem]:col-span-6',
} as const
