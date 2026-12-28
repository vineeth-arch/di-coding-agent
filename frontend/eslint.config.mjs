import js from '@eslint/js'
import reactHooks from 'eslint-plugin-react-hooks'
import globals from 'globals'
import tseslint from 'typescript-eslint'

// People see one name, "Design Insaeit Agent". Upstream merges bring the old
// ones back. "Jaz Cloud" is a real service; X-Jaz-* and Jaz.* are wire names.
const oldName = String.raw`/(?<![-\w])Jaz(?![-\w]| Cloud|\.[a-z])|Agentic OS/`
const noOldName = {
  selector: `:matches(Literal[value=${oldName}], JSXText[value=${oldName}], TemplateElement[value.raw=${oldName}])`,
  message: 'Say "Design Insaeit Agent" in text people see.',
}

export default tseslint.config(
  {
    ignores: [
      'out/**',
      'dist/**',
      'dist-web/**',
      'resources/**',
      'src/renderer/public/**',
      'src/renderer/src/routeTree.gen.ts',
    ],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ['**/*.{ts,tsx}'],
    languageOptions: {
      globals: {
        ...globals.es2023,
      },
    },
    rules: {
      '@typescript-eslint/no-unused-vars': [
        'error',
        { argsIgnorePattern: '^_', varsIgnorePattern: '^_', caughtErrorsIgnorePattern: '^_' },
      ],
      'no-undef': 'off',
    },
  },
  {
    files: ['electron.vite.config.ts', 'src/main/**/*.ts', 'src/preload/**/*.ts'],
    languageOptions: {
      globals: {
        ...globals.node,
      },
    },
  },
  {
    // Tests run in Bun, which has both Node's and the browser's globals.
    files: ['**/*.test.mjs', '**/testdata/*.mjs'],
    languageOptions: {
      globals: {
        ...globals.node,
        ...globals.browser,
      },
    },
  },
  {
    files: ['src/renderer/**/*.{ts,tsx}'],
    plugins: {
      'react-hooks': reactHooks,
    },
    languageOptions: {
      globals: {
        ...globals.browser,
      },
    },
    rules: {
      'react-hooks/exhaustive-deps': 'warn',
      'react-hooks/rules-of-hooks': 'error',
    },
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    ignores: [
      // Text for agents, or the names other services know the app by.
      'src/preload/claudeVoice.ts',
      'src/renderer/src/components/apps/MCPAppFrame.tsx',
      'src/renderer/src/lib/api/cloudGitHub.ts',
      'src/renderer/src/lib/browserApi.ts',
      'src/renderer/src/lib/computerRepl.ts',
    ],
    rules: { 'no-restricted-syntax': ['error', noOldName] },
  },
)
