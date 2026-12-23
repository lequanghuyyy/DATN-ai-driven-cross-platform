import { StrictMode } from 'react';
import { Capacitor } from '@capacitor/core';
import { createRoot } from 'react-dom/client';
import { App } from './app/App';
import './app/styles.css';
import './app/native-density.css';
import { AuthProvider } from './features/auth/AuthProvider';
import { RealtimeProvider } from './features/realtime/RealtimeProvider';

const element = document.getElementById('root');
if (!element) throw new Error('Root element is missing');
document.documentElement.toggleAttribute('data-native-app', Capacitor.isNativePlatform());
createRoot(element).render(<StrictMode><AuthProvider><RealtimeProvider><App /></RealtimeProvider></AuthProvider></StrictMode>);
