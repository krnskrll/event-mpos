import '../core/format/money.dart';

/// How a flow B sale was paid. [label] is the app's, [receipt] the printed name.
enum PayMethod {
  cash('CASH', 'Cash', 'Tunai'),
  cardEdc('CARD_EDC', 'Card EDC', 'Kartu EDC'),
  qrisEdc('QRIS_EDC', 'QRIS EDC', 'QRIS EDC');

  const PayMethod(this.code, this.label, this.receipt);

  final String code;
  final String label;
  final String receipt;

  static PayMethod? of(String code) => values.where((m) => m.code == code).firstOrNull;
}

class Payment {
  const Payment(this.method, this.amount, {this.cashReceived, this.reference});

  factory Payment.fromJson(Map<String, dynamic> j) => Payment(
    PayMethod.of(j['method'])!,
    (j['amount'] as num).toDouble(),
    cashReceived: (j['cashReceived'] as num?)?.toDouble(),
    reference: j['reference'],
  );

  final PayMethod method;
  final double amount;
  final double? cashReceived;

  /// Approval code from the card machine's slip (Card EDC, QRIS EDC).
  final String? reference;

  double get change => (cashReceived ?? amount) - amount;

  Map<String, dynamic> toJson() => {
    'method': method.code,
    'amount': amount,
    'cashReceived': ?cashReceived,
    'reference': ?reference,
  };

  /// What the server needs; it takes the amount from its own total.
  Map<String, dynamic> toRequest() => {
    'method': method.code,
    if (cashReceived != null) 'cashReceived': cashReceived!.round(),
    'reference': ?reference,
  };

  /// "Cash Rp 200.000" or "Card EDC · 482913".
  String get summary =>
      method == PayMethod.cash ? '${method.label} ${rupiah(cashReceived ?? amount)}' : '${method.label} · $reference';
}
