import type {SidebarsConfig} from '@docusaurus/plugin-content-docs';

const sidebars: SidebarsConfig = {
  docsSidebar: [
    'intro',
    'getting-started',
    'why-foundry',
    {
      type: 'category',
      label: 'Core Concepts',
      collapsed: false,
      items: [
        'core-concepts/workflows',
        'core-concepts/step-types',
        'core-concepts/architecture',
        'core-concepts/cost-management',
        'core-concepts/llm-providers',
        'core-concepts/workflow-schema',
        'core-concepts/template-variables',
        'core-concepts/secrets',
      ],
    },
    {
      type: 'category',
      label: 'Guides',
      items: [
        'guides/examples',
        'guides/agent-loops',
        'guides/custom-step-handlers',
        'guides/deployment',
        'guides/observability',
        'guides/protocols',
        'guides/migration',
      ],
    },
    {
      type: 'category',
      label: 'SDKs',
      items: [
        'sdks/index',
        'sdks/go-sdk',
        'api-reference/python-sdk',
        'api-reference/typescript-sdk',
      ],
    },
    {
      type: 'category',
      label: 'API Reference',
      items: [
        'api-reference/rest-api',
      ],
    },
    'benchmarks',
    'troubleshooting',
    {
      type: 'category',
      label: 'Community',
      items: [
        'community/contributing',
        'community/code-of-conduct',
      ],
    },
    'changelog',
  ],
};

export default sidebars;
