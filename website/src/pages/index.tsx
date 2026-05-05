import type {ReactNode} from 'react';
import clsx from 'clsx';
import Link from '@docusaurus/Link';
import useDocusaurusContext from '@docusaurus/useDocusaurusContext';
import Layout from '@theme/Layout';
import Heading from '@theme/Heading';
import CodeBlock from '@theme/CodeBlock';

import styles from './index.module.css';

const features = [
  {
    icon: '📐',
    title: 'Declarative Capability Graphs',
    description:
      'Define workflows as YAML DAGs with typed step nodes. No imperative code, no replay bugs — just declare what you want.',
  },
  {
    icon: '🧠',
    title: 'AI-Native Primitives',
    description:
      'First-class inference, tool-call, and human-in-the-loop steps. Built for agents, not bolted on.',
  },
  {
    icon: '⚡',
    title: 'Latency-Aware Scheduling',
    description:
      'Separate worker pools for inference, I/O, CPU, and human approval — each sized for its workload profile.',
  },
  {
    icon: '💰',
    title: 'Cost Budget Enforcement',
    description:
      'Per-workflow USD budgets. Steps auto-suspend when the budget is exceeded. Resume after review.',
  },
  {
    icon: '🔧',
    title: 'Single Binary, Zero Dependencies',
    description:
      'One Go binary with embedded SQLite for dev. PostgreSQL for production. No Kafka, no Zookeeper, no pain.',
  },
  {
    icon: '🔁',
    title: 'Checkpoint Recovery (O(1))',
    description:
      'Checkpoint-based state model recovers in constant time. No event-sourced O(n) replay overhead.',
  },
];

function HomepageHeader() {
  const {siteConfig} = useDocusaurusContext();
  return (
    <header className={clsx('hero hero--foundry', styles.heroBanner)}>
      <div className="container">
        <Heading as="h1" className={clsx('hero__title--foundry', styles.heroTitle)}>
          {siteConfig.title}
        </Heading>
        <p className={clsx('hero__subtitle--foundry', styles.heroSubtitle)}>
          {siteConfig.tagline}
        </p>
        <div className={styles.installBlock}>
          <code className={styles.installCommand}>
            go install github.com/foundry-ai/foundry/cmd/foundry@latest
          </code>
        </div>
        <div className={styles.buttons}>
          <Link className="button button--primary button--lg" to="/docs/getting-started">
            Get Started →
          </Link>
          <Link className="button button--secondary button--lg" to="/playground">
            Try Playground 🔬
          </Link>
          <Link
            className="button button--outline button--lg"
            to="https://github.com/foundry-ai/foundry">
            GitHub ⭐
          </Link>
        </div>
      </div>
    </header>
  );
}

function FeatureGrid() {
  return (
    <section className={styles.features}>
      <div className="container">
        <div className="feature-grid">
          {features.map((feature, idx) => (
            <div key={idx} className="feature-card">
              <span style={{fontSize: '2rem'}}>{feature.icon}</span>
              <Heading as="h3">{feature.title}</Heading>
              <p>{feature.description}</p>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}

function ComparisonSection() {
  return (
    <section className={styles.comparison}>
      <div className="container">
        <Heading as="h2" className="text--center" style={{marginBottom: '2rem'}}>
          Why Foundry over Temporal?
        </Heading>
        <table className="comparison-table">
          <thead>
            <tr>
              <th></th>
              <th>Foundry</th>
              <th>Temporal</th>
            </tr>
          </thead>
          <tbody>
            <tr>
              <td>Programming Model</td>
              <td>Declarative capability graphs</td>
              <td>Imperative code-as-workflow</td>
            </tr>
            <tr>
              <td>Agent Primitives</td>
              <td>Native inference, I/O, human gates</td>
              <td>Custom activity wrappers</td>
            </tr>
            <tr>
              <td>Scheduling</td>
              <td>Latency-aware (typed pools)</td>
              <td>Uniform FIFO queue</td>
            </tr>
            <tr>
              <td>Cost Management</td>
              <td>Per-workflow budgets</td>
              <td>No cost awareness</td>
            </tr>
            <tr>
              <td>State Recovery</td>
              <td>Checkpoint O(1)</td>
              <td>Event-sourced O(n)</td>
            </tr>
            <tr>
              <td>Deployment</td>
              <td>Single binary</td>
              <td>Multi-service cluster</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  );
}

function ArchitectureDiagram() {
  return (
    <section className={styles.architecture}>
      <div className="container">
        <Heading as="h2" className="text--center" style={{marginBottom: '1rem'}}>
          How It Works
        </Heading>
        <p className="text--center" style={{marginBottom: '2rem', opacity: 0.8, maxWidth: '600px', margin: '0 auto 2rem'}}>
          YAML workflows are parsed into DAGs, scheduled by latency class, and executed across
          typed worker pools — all within a single binary.
        </p>
        <div className={styles.archGrid}>
          <div className={styles.archCard}>
            <span className={styles.archIcon}>📄</span>
            <strong>1. Define</strong>
            <p>Write workflows as YAML with typed steps and dependencies</p>
          </div>
          <div className={styles.archArrow}>→</div>
          <div className={styles.archCard}>
            <span className={styles.archIcon}>🔍</span>
            <strong>2. Parse & Validate</strong>
            <p>DAG cycle detection, step type validation, cost model checks</p>
          </div>
          <div className={styles.archArrow}>→</div>
          <div className={styles.archCard}>
            <span className={styles.archIcon}>⚡</span>
            <strong>3. Schedule</strong>
            <p>Latency-aware dispatch to inference, I/O, CPU, and human pools</p>
          </div>
          <div className={styles.archArrow}>→</div>
          <div className={styles.archCard}>
            <span className={styles.archIcon}>✅</span>
            <strong>4. Execute & Track</strong>
            <p>Run handlers, track costs, checkpoint state, stream results</p>
          </div>
        </div>
        <div className="text--center" style={{marginTop: '2rem'}}>
          <Link className="button button--outline button--primary" to="/docs/core-concepts/architecture">
            Deep Dive: Architecture →
          </Link>
        </div>
      </div>
    </section>
  );
}

function QuickExample() {
  const yamlExample = `name: customer-support-agent
version: "1.0"
cost_budget: 0.50

steps:
  - id: classify
    type: inference
    handler: openai.chat
    config:
      model: gpt-4o-mini
      system_prompt: "Classify this ticket: {input.text}"

  - id: retrieve
    type: io
    handler: knowledge_base.search
    dependencies: [classify]

  - id: respond
    type: inference
    handler: openai.chat
    dependencies: [classify, retrieve]
    config:
      model: gpt-4o
      system_prompt: "Generate a helpful response."`;

  return (
    <section className={styles.example}>
      <div className="container">
        <Heading as="h2" className="text--center" style={{marginBottom: '2rem'}}>
          Define a Workflow in Seconds
        </Heading>
        <CodeBlock language="yaml" title="customer-support.yaml">
          {yamlExample}
        </CodeBlock>
      </div>
    </section>
  );
}

function SDKSection() {
  return (
    <section className={styles.sdks}>
      <div className="container">
        <Heading as="h2" className="text--center" style={{marginBottom: '2rem'}}>
          Your Language, Your Choice
        </Heading>
        <div className={styles.sdkGrid}>
          <div className={styles.sdkCard}>
            <strong>Go SDK</strong>
            <code>go get github.com/foundry-ai/foundry/pkg/sdk</code>
            <p>Type-safe client + fluent workflow builder</p>
          </div>
          <div className={styles.sdkCard}>
            <strong>Python SDK</strong>
            <code>pip install foundry-sdk</code>
            <p>Async support + CLI included</p>
          </div>
          <div className={styles.sdkCard}>
            <strong>TypeScript SDK</strong>
            <code>npm install @foundry-ai/sdk</code>
            <p>Full type definitions + streaming</p>
          </div>
        </div>
        <div className="text--center" style={{marginTop: '1.5rem'}}>
          <Link className="button button--outline button--primary" to="/docs/sdks">
            SDK Documentation →
          </Link>
        </div>
      </div>
    </section>
  );
}

export default function Home(): ReactNode {
  return (
    <Layout
      title="AI-Native Workflow Orchestration"
      description="Foundry is an AI-native open-source workflow orchestration engine with declarative capability graphs, latency-aware scheduling, and cost-budget enforcement.">
      <HomepageHeader />
      <main>
        <FeatureGrid />
        <ArchitectureDiagram />
        <QuickExample />
        <ComparisonSection />
        <SDKSection />
      </main>
    </Layout>
  );
}
