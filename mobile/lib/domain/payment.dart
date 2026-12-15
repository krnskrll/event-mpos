import '../core/format/money.dart';

/// How a flow B sale was paid. [label] is the app's, [receipt] the printed name.
enum PayMethod {
  cash('CASH', 'Cash', 'Tunai'),
  cardEdc('CARD_EDC', 'Card EDC', 'Kartu EDC'),
  qrisEdc('QRIS_EDC', 'QRIS EDC', 'QRIS EDC'),
  qrisDynamic('QRIS_DYNAMIC', 'QRIS Dynamic', 'QRIS Dinamis');

  const PayMethod(this.code, this.label, this.receipt);

  final String code;
  final String label;
  final String receipt;

  static PayMethod? of(String code) => values.where((m) => m.code == code).firstOrNull;
}

class Payment {
  const Payment(this.method, this.amount, {this.cashReceived, this.reference, this.paymentId, this.issuer});

  factory Payment.fromJson(Map<String, dynamic> j) => Payment(
    PayMethod.of(j['method'])!,
    (j['amount'] as num).toDouble(),
    cashReceived: (j['cashReceived'] as num?)?.toDouble(),
    reference: j['reference'],
    paymentId: j['paymentId'],
    issuer: j['issuer'],
  );

  final PayMethod method;
  final double amount;
  final double? cashReceived;

  /// Approval code: from the card machine's slip (Card EDC, QRIS EDC) or DOKU (QRIS Dynamic).
  final String? reference;

  /// QRIS Dynamic: the paid QR on the server, and the customer's app or bank.
  final String? paymentId;
  final String? issuer;

  double get change => (cashReceived ?? amount) - amount;

  Map<String, dynamic> toJson() => {
    'method': method.code,
    'amount': amount,
    'cashReceived': ?cashReceived,
    'reference': ?reference,
    'paymentId': ?paymentId,
    'issuer': ?issuer,
  };

  /// What the server needs; it takes the amount from its own total.
  Map<String, dynamic> toRequest() => {
    'method': method.code,
    if (cashReceived != null) 'cashReceived': cashReceived!.round(),
    if (method != PayMethod.qrisDynamic) 'reference': ?reference,
    'paymentId': ?paymentId,
  };

  /// "Cash Rp 200.000" or "Card EDC · 482913".
  String get summary => switch (method) {
    PayMethod.cash => '${method.label} ${rupiah(cashReceived ?? amount)}',
    PayMethod.qrisDynamic => [method.label, ?issuer].join(' · '),
    _ => '${method.label} · $reference',
  };
}
