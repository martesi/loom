export const GROUP_SPACING_KEY = 'canvas_group_spacing'
export const DEFAULT_GROUP_SPACING = 120
export const GROUP_SPACING_CHOICES = [60, 120, 180, 240] as const

export function parseGroupSpacing(value: string): number {
  const number = Number(value)
  return (
    GROUP_SPACING_CHOICES.find(
      (choice) => String(choice) === value && choice === number
    ) ?? DEFAULT_GROUP_SPACING
  )
}
