import {defineConfig} from '@playwright/test';
import base from './playwright.ai03.config';
export default defineConfig({...base,testMatch:'ai03-26.live.ts',timeout:90000,outputDir:'test-results/ai03-26-ui/go-wizard-browser'});
