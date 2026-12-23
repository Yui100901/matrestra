import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { Design } from './design/theme'
import { Console } from '@entry'

createRoot(document.getElementById('root')!).render(
  <StrictMode><Design><Console /></Design></StrictMode>,
)
