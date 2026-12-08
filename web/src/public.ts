import './app.css'
import { mount } from 'svelte'
import { registerPWA } from './lib/pwa'
import Public from './routes/Public.svelte'

mount(Public, { target: document.getElementById('app')! })
registerPWA()
