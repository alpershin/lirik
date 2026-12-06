import './app.css'
import { mount } from 'svelte'
import Public from './routes/Public.svelte'

mount(Public, { target: document.getElementById('app')! })
