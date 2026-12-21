import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { LogoLoader, Skeleton } from './Loaders'
import { Button } from './ui'

describe('brand loaders', () => {
  afterEach(cleanup)

  it('announces a full-page load with the brand mark', () => {
    render(<LogoLoader full />)
    const status = screen.getByRole('status')
    expect(status).toHaveTextContent('Cargando…')
    expect(status.querySelector('svg text')).toHaveTextContent('SUPELLEX')
  })

  it('renders skeleton rows and a hidden loading label', () => {
    render(<Skeleton rows={3} />)
    expect(screen.getByRole('status')).toBeInTheDocument()
    expect(screen.getByText('Cargando…')).toBeInTheDocument()
    expect(screen.getAllByTestId('skeleton-row')).toHaveLength(3)
  })

  it('locks a busy button and marks it busy', () => {
    render(<Button busy>Guardar</Button>)
    const b = screen.getByRole('button', { name: /Guardar/ })
    expect(b).toBeDisabled()
    expect(b).toHaveAttribute('aria-busy', 'true')
  })
})
