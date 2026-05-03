import React from 'react';
import Layout from '@theme/Layout';
import Playground from '@site/src/components/Playground';

export default function PlaygroundPage(): React.ReactElement {
  return (
    <Layout
      title="Playground"
      description="Try Foundry workflows in your browser — no installation required.">
      <Playground />
    </Layout>
  );
}
