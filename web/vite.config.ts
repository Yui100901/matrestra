import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig(({ mode }) => {
  const lab = mode === 'lab-core' || mode === 'lab-full'
  return {
    resolve: {
      alias: {
        '@entry': lab ? '/src/features/Lab.tsx' : '/src/features/Console.tsx',
        '@assembly': mode === 'lab-full' ? '/assemblies/full.json' : '/assemblies/core.json',
      },
    },
    plugins: [react()],
    build: {
      outDir: lab ? 'dist-' + mode : 'dist',
      target: 'es2022',
      rolldownOptions: {
        output: {
          codeSplitting: {
            groups: [{ name: 'react', test: /node_modules[\\/](react|react-dom|scheduler)[\\/]/ }],
          },
        },
      },
    },
    server: {
      proxy: {
        '/api/': 'http://127.0.0.1:7331',
        '/readyz': 'http://127.0.0.1:7331',
      },
    },
  }
})
