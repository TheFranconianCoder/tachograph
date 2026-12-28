import { mount } from 'svelte';

import 'tool-roll/style.css';
import './app.css';
import { installModalFocusTrap } from './lib/focusTrap';
import { initTheme } from './lib/theme.svelte';
import App from './App.svelte';

const target = document.getElementById('app');
if (!target) throw new Error('#app is missing');

installModalFocusTrap();
initTheme();

export default mount(App, { target });
