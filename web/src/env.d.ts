import type UIcon from './components/UIcon.vue'
declare module 'vue' {
  export interface GlobalComponents { UIcon: typeof UIcon }
}
