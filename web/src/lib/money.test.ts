import { formatRupiah } from './money'

describe('formatRupiah', () => {
  it('groups thousands with dots and has no decimals', () => {
    expect(formatRupiah(350000)).toBe('Rp 350.000')
    expect(formatRupiah(1050000)).toBe('Rp 1.050.000')
    expect(formatRupiah(0)).toBe('Rp 0')
    expect(formatRupiah(999)).toBe('Rp 999')
  })

  it('uses a plain space so the amount can wrap predictably', () => {
    expect(formatRupiah(1500000)).not.toContain(' ')
  })

  it('shows a refund of a large amount in full', () => {
    expect(formatRupiah(1234567890)).toBe('Rp 1.234.567.890')
  })
})
