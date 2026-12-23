import { mount } from 'svelte'
import App from './app/App.svelte'
import './state/theme.svelte'
import './styles/tokens.css'
import './styles/palettes.css'
import './styles/global.css'
import './styles/bits.css'

mount(App, { target: document.getElementById('app')! })
