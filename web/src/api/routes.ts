// The full contract is available to the type checker. Vite supplies only
// the paths owned by modules compiled into this particular package.
type Routes = typeof import('./generated').endpoints
declare const __MATRESTRA_ENDPOINTS__: Partial<Routes> & Pick<Routes, 'ready'>
export const endpoints = __MATRESTRA_ENDPOINTS__
