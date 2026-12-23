import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import { packages, routesFor } from './package-routes.ts'

export default defineConfig(({ mode }) => {
  const lab = mode === 'lab-core' || mode === 'lab-full'
  const features = packages.has(mode)
  return {
    define: { __MATRESTRA_ENDPOINTS__: JSON.stringify(routesFor(mode)) },
    resolve: {
      alias: {
        '@features': features ? '/src/features/packages/' + mode + '.tsx' : '/src/features/packages/core.ts',
        '@entry': lab ? '/src/features/Lab.tsx' : '/src/features/Console.tsx',
        '@assembly': mode === 'lab-full' ? '/assemblies/full.json' : '/assemblies/core.json',
      },
    },
    plugins: [react()],
    build: {
      outDir: (lab || features) ? 'dist-' + mode : 'dist',
      target: 'es2022',
      rolldownOptions: {
        output: {
          // Match the host's flat asset allowlist even when shared CSS
          // Modules would otherwise produce a name like access.module-*.js.
          chunkFileNames: 'assets/chunk-[hash].js',
          assetFileNames: 'assets/resource-[hash][extname]',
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
