import './assets/main.css'
import { createApp } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import ui from '@nuxt/ui/vue-plugin'
import { addCollection } from '@iconify/vue'
import iconSet from './icons.json'
import App from './App.vue'

// 离线图标：只注册实际用到的一小部分 Lucide 图标
addCollection(iconSet as never)

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'library', component: () => import('./pages/Library.vue') },
    { path: '/read/:id(\\d+)', name: 'reader', component: () => import('./pages/Reader.vue') },
    { path: '/settings', name: 'settings', component: () => import('./pages/Settings.vue') },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
  scrollBehavior: () => ({ top: 0 }),
})

createApp(App).use(router).use(ui).mount('#app')
