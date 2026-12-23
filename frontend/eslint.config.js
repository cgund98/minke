import js from '@eslint/js'
import prettier from 'eslint-config-prettier'
import svelte from 'eslint-plugin-svelte'
import { defineConfig, globalIgnores } from 'eslint/config'
import globals from 'globals'
import ts from 'typescript-eslint'

export default defineConfig(
  globalIgnores([
    'dist/',
    'playwright-report/',
    'test-results/',
    'src-tauri/',
    'src/api/schema.d.ts'
  ]),
  js.configs.recommended,
  ts.configs.recommended,
  svelte.configs.recommended,
  {
    languageOptions: { globals: globals.browser },
    // TypeScript already reports names that do not exist.
    rules: { 'no-undef': 'off' }
  },
  {
    files: ['**/*.svelte', '**/*.svelte.ts'],
    languageOptions: { parserOptions: { parser: ts.parser } }
  },
  {
    // The OS is reached from one place, so the UI also runs in a browser.
    files: ['src/**'],
    ignores: ['src/infra/**'],
    rules: {
      'no-restricted-imports': [
        'error',
        { patterns: [{ group: ['@tauri-apps/*'], message: 'Go through src/infra.' }] }
      ]
    }
  },
  prettier,
  svelte.configs.prettier
)
