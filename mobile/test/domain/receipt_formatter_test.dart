import 'package:flutter_test/flutter_test.dart';
import 'package:mpos/domain/payment.dart';
import 'package:mpos/domain/receipt.dart';

ReceiptData _sample({
  double discount = 15400,
  List<ReceiptLine>? items,
  String location = 'Bazaar Ramadan GI',
  ReceiptSettings settings = const ReceiptSettings(),
  Payment? payment,
}) => ReceiptData(
  payment: payment,
  store: 'Glow Mart Bandung',
  location: location,
  address: 'Jl. Asia Afrika No. 120, Bandung',
  staffName: 'Bella',
  orderNumberDisplay: '#003',
  referenceId: 'ORD-20260630-EV01-003',
  customerName: 'Aisha Rahman',
  customerTier: 'PLATINUM',
  items:
      items ??
      const [
        ReceiptLine('Daily Mineral Sunscreen SPF50', 1, 99000),
        ReceiptLine('Gentle Foaming Cleanser 150ml', 1, 55000),
      ],
  subtotal: 154000,
  discount: discount,
  promotionName: '10% off everything',
  total: 154000 - discount,
  dateText: '30/06/2026 13:24',
  settings: settings,
);

void main() {
  test('flow B prints LUNAS with the method instead of the pay-at-cashier note', () {
    final cash = ReceiptFormatter.format(_sample(payment: const Payment(PayMethod.cash, 138600, cashReceived: 150000)));
    expect(
      cash,
      containsAllInOrder([
        '          ** LUNAS **',
        'Tunai                 Rp 150.000',
        'Kembalian              Rp 11.400',
      ]),
    );
    expect(cash.join('\n'), isNot(contains('Bayar di kasir')));
    final card = ReceiptFormatter.format(
      _sample(payment: const Payment(PayMethod.cardEdc, 138600, reference: '482913')),
    );
    expect(card, containsAllInOrder(['Kartu EDC             Rp 138.600', 'APPR CODE                 482913']));
    const qris = Payment(PayMethod.qrisDynamic, 138600, reference: 'TW2026121509', paymentId: 'p1', issuer: 'GoPay');
    expect(
      ReceiptFormatter.format(_sample(payment: qris)),
      containsAllInOrder(['QRIS Dinamis          Rp 138.600', 'Ref DOKU TW2026121509', 'GoPay']),
    );
    // The server gets the paid QR, not DOKU's reference (it has its own).
    expect(qris.toRequest(), {'method': 'QRIS_DYNAMIC', 'paymentId': 'p1'});
    expect(Payment.fromJson(qris.toJson()).summary, 'QRIS Dynamic · GoPay');
  });

  test('store on top, framed order number, staff and customer, Indonesian footer; every line fits 58 mm', () {
    final lines = ReceiptFormatter.format(_sample());
    expect(lines.every((l) => l.length <= ReceiptFormatter.width), isTrue);
    expect(lines.first, '       GLOW MART BANDUNG');
    expect(lines, containsAllInOrder(['Bazaar Ramadan GI'.padLeft(24), '=' * 32, '          PESANAN #003', '=' * 32]));
    expect(lines, contains('30/06/2026 13:24    Kasir: Bella'));
    final text = lines.join('\n');
    for (final field in [
      'Jl. Asia Afrika No. 120,',
      'Pelanggan: Aisha Rahman',
      '(PLATINUM)',
      'Diskon (10% off',
      'Bayar di kasir',
      'Terima kasih',
      'Bukan faktur pajak',
    ]) {
      expect(text, contains(field));
    }
    expect(lines, contains('TOTAL                 Rp 138.600'));
  });

  test('an outlet named like the store prints the name once', () {
    final lines = ReceiptFormatter.format(_sample(location: 'Glow Mart Bandung'));
    expect(lines.where((l) => l.trim().toUpperCase() == 'GLOW MART BANDUNG'), hasLength(1));
  });

  test('Pengaturan Struk: contact under the address, note above Terima kasih, hidden lines left out', () {
    const settings = ReceiptSettings(
      phone: '0812-3456-7890',
      instagram: 'glowmart.bdg',
      note: 'Tukar barang maks. 3 hari dengan struk ini',
      showAddress: false,
      showStaff: false,
      showCustomer: false,
    );
    final lines = ReceiptFormatter.format(_sample(settings: settings));
    expect(lines.every((l) => l.length <= ReceiptFormatter.width), isTrue);
    expect(lines, containsAllInOrder([' 0812-3456-7890 · @glowmart.bdg', '=' * 32]));
    expect(
      lines,
      containsAllInOrder([
        'Bayar di kasir dengan struk ini',
        'Tukar barang maks. 3 hari dengan',
        '           struk ini',
        '          Terima kasih',
      ]),
    );
    final text = lines.join('\n');
    for (final hidden in ['Jl. Asia Afrika', 'Kasir: Bella', 'Pelanggan']) {
      expect(text, isNot(contains(hidden)));
    }
    expect(lines, contains('30/06/2026 13:24'));
  });

  test('device data without settings prints like before', () {
    final d = ReceiptSettings.fromJson(null);
    expect([d.showAddress, d.showStaff, d.showCustomer, d.phone, d.note], [true, true, true, '', '']);
  });

  test('long item names wrap instead of losing the shade', () {
    final lines = ReceiptFormatter.format(
      _sample(items: const [ReceiptLine('Velvet Matte Lipstick — Rose — Plum (limited)', 2, 178000)]),
    );
    expect(lines, containsAll(['2 x Velvet Matte Lipstick — Rose', '— Plum (limited)']));
  });

  test('no discount line without a discount', () {
    expect(ReceiptFormatter.format(_sample(discount: 0)).join('\n'), isNot(contains('Diskon')));
  });
}
