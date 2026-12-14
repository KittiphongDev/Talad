import { BookOpen, Dumbbell, House, Puzzle, Shapes, Shirt, Smartphone, type LucideIcon } from 'lucide-react'

export const categoryIcons: Record<string, LucideIcon> = {
  electronics: Smartphone,
  fashion: Shirt,
  books: BookOpen,
  home: House,
  sports: Dumbbell,
  hobby: Puzzle,
  other: Shapes,
}
