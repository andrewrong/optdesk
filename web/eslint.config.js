// ESLint flat config (ADR 0034, Enforcement). Only ESLint core and typescript-eslint rules are used
// (`no-restricted-imports`, `no-restricted-syntax`, `no-restricted-globals`). Every message starts with a tag.
// The dependency list is checked by scripts/check-frontend-deps.mjs against frontend-whitelist.json.
import tseslint from 'typescript-eslint'

const restrictedImports = {
  patterns: [
    {
      group: ['echarts', 'echarts/*'],
      message: '[second-library] Charts go through recharts and the shadcn chart component (ADR 0034).',
    },
    {
      group: ['framer-motion', 'react-icons/*', '@mui/*', '@chakra-ui/*', '@mantine/*', '@emotion/*'],
      message: '[second-library] A second library for a job already covered (ADR 0034).',
    },
  ],
}

// Base components live in src/components/ui; everything else imports them from there, never radix-ui.
const outsideUiImports = {
  patterns: [
    ...restrictedImports.patterns,
    {
      group: ['radix-ui', '@radix-ui/*'],
      message: '[base-component] Use the component in src/components/ui, not radix-ui.',
    },
  ],
}

const syntaxEverywhere = [
  {
    selector: "JSXAttribute[name.name='dangerouslySetInnerHTML']",
    message: '[inner-html] dangerouslySetInnerHTML is forbidden.',
  },
  {
    selector:
      'MemberExpression[property.name=/^(fetch|XMLHttpRequest|WebSocket|EventSource|sendBeacon)$/]',
    message: '[network] The browser makes no network request; the payload is embedded in the page.',
  },
  {
    selector: 'ImportSpecifier[imported.name=/^(getGroupedRowModel|getExpandedRowModel)$/]',
    message: '[table-aggregation] No TanStack grouping or aggregation; Python sends every figure.',
  },
  {
    selector:
      "CallExpression[callee.property.name='reduce']:has(BinaryExpression[operator='+'], AssignmentExpression[operator='+='])",
    message: '[reduce-sum] No sum over displayed values; Python sends every figure.',
  },
]

// Pages take colours and sizes from the theme (docs/design/site-look.md): no raw colour, no arbitrary pixel class.
const HEX = '(^|[^\\w&])#[0-9a-fA-F]{3,8}\\b'
const RGB = '\\b(rgb|rgba|hsl|hsla)\\('
const ARBITRARY_PX = '\\[-?[0-9.]+px\\]'
const colourMessage = '[theme-token] Use a theme token (var(--name) or a token class), not a raw colour literal.'
const pxMessage = '[theme-token] Use a Tailwind scale class or a theme size token, not an arbitrary [Npx] value.'
const syntaxInPages = ['Literal', 'TemplateElement'].flatMap((node) => {
  const value = node === 'Literal' ? 'value' : 'value.cooked'
  return [
    { selector: `${node}[${value}=/${HEX}/]`, message: colourMessage },
    { selector: `${node}[${value}=/${RGB}/]`, message: colourMessage },
    { selector: `${node}[${value}=/${ARBITRARY_PX}/]`, message: pxMessage },
  ]
})

const globals = ['fetch', 'XMLHttpRequest', 'WebSocket', 'EventSource'].map((name) => ({
  name,
  message: '[network] The browser makes no network request; the payload is embedded in the page.',
}))

export default tseslint.config(
  { ignores: ['dist/**', 'node_modules/**', 'src/generated/**'] },
  ...tseslint.configs.recommended,
  {
    files: ['src/**/*.{ts,tsx}'],
    ignores: ['src/components/ui/**'],
    rules: {
      'no-restricted-imports': ['error', outsideUiImports],
      'no-restricted-syntax': ['error', ...syntaxEverywhere],
      'no-restricted-globals': ['error', ...globals],
    },
  },
  {
    files: ['src/pages/**/*.{ts,tsx}'],
    rules: {
      'no-restricted-syntax': ['error', ...syntaxEverywhere, ...syntaxInPages],
    },
  },
  {
    files: ['src/components/ui/**/*.{ts,tsx}'],
    rules: {
      'no-restricted-imports': ['error', restrictedImports],
      'no-restricted-syntax': ['error', ...syntaxEverywhere],
      'no-restricted-globals': ['error', ...globals],
    },
  },
)
