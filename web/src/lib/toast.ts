import { ref } from 'vue'

interface Notice {
  title: string
  description?: string
  color?: string
  icon?: string
}
export const notice = ref<Notice | null>(null)
let timer: number
export function useToast() {
  return {
    add(value: Notice) {
      window.clearTimeout(timer)
      notice.value = value
      timer = window.setTimeout(
        () => {
          notice.value = null
        },
        value.color === 'error' ? 5500 : 3000,
      )
    },
  }
}
