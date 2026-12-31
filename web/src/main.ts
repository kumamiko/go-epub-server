import './assets/main.css'
import './assets/shelf.css'
import './assets/reading.css'
import { createApp } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import UIcon from './components/UIcon.vue'
import App from './App.vue'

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

createApp(App).use(router).component('UIcon', UIcon).mount('#app')
