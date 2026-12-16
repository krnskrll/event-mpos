import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:qr_flutter/qr_flutter.dart';

import '../../app/theme.dart';
import '../../app/widgets.dart';
import '../../core/connectivity.dart';
import '../../core/format/money.dart';
import '../../data/cart/cart_notifier.dart';
import '../../data/order/order_repository.dart';
import '../../data/payment/qris_repository.dart';
import '../../data/session/session.dart';
import '../../domain/payment.dart';
import '../cart/order_panel.dart';

/// Flow B: after Checkout the cashier takes the payment; the order is saved only once it is paid.
class PaymentScreen extends ConsumerStatefulWidget {
  const PaymentScreen({super.key});

  @override
  ConsumerState<PaymentScreen> createState() => _PaymentScreenState();
}

class _PaymentScreenState extends ConsumerState<PaymentScreen> {
  final _cash = TextEditingController();
  final _code = TextEditingController();
  PayMethod? _method;
  bool _saving = false;
  String? _error;

  // QRIS Dynamic: the sale's number is taken with the first QR, so a later order keeps it.
  SaleTicket? _ticket;
  Qris? _qr;
  Timer? _timer;
  int _ticks = 0;

  @override
  void dispose() {
    _timer?.cancel();
    _cash.dispose();
    _code.dispose();
    super.dispose();
  }

  double get _received => double.tryParse(_cash.text.replaceAll('.', '')) ?? 0;

  void _pick(PayMethod? m) {
    setState(() {
      _method = m;
      _cash.clear();
      _code.clear();
      _error = null;
    });
    if (m == PayMethod.qrisDynamic) _newQr();
  }

  /// Leaving a QR switches it off first; if the customer paid meanwhile, the sale is done.
  Future<void> _leave(VoidCallback then) async {
    final qr = _qr;
    if (qr == null || !qr.pending) {
      _stopQr();
      then();
      return;
    }
    await _guard(() async {
      final q = await ref.read(qrisRepositoryProvider).cancel(qr.id);
      if (q.paid) return _paidByQr(q);
      _stopQr();
      then();
    });
  }

  void _stopQr() {
    _timer?.cancel();
    _qr = null;
  }

  Future<void> _newQr() => _guard(() async {
    final event = ref.read(sessionEventProvider)!;
    _ticket ??= await ref.read(orderRepositoryProvider).reserve(event);
    final qr = await ref
        .read(qrisRepositoryProvider)
        .create(event.id, OrderRepository.request(_ticket!, ref.read(cartProvider)));
    setState(() => _qr = qr);
    _timer?.cancel();
    _timer = Timer.periodic(const Duration(seconds: 1), (_) => _tick());
  });

  /// Every second the countdown; every 3 seconds the server (which asks DOKU).
  Future<void> _tick() async {
    final qr = _qr;
    if (qr == null || !qr.pending || _saving) return;
    setState(() => _ticks++);
    if (DateTime.now().isAfter(qr.expiresAt)) {
      _timer?.cancel();
      return _guard(() async {
        final q = await ref.read(qrisRepositoryProvider).cancel(qr.id);
        q.paid ? await _paidByQr(q) : setState(() => _qr = q);
      });
    }
    if (_ticks % 3 == 0) await _checkQr(quiet: true);
  }

  Future<void> _checkQr({bool quiet = false}) async {
    final qr = _qr;
    if (qr == null) return;
    try {
      final q = await ref.read(qrisRepositoryProvider).status(qr.id);
      if (q.paid) return await _paidByQr(q);
      if (mounted) setState(() => _qr = q);
    } catch (e) {
      if (!quiet && mounted) setState(() => _error = '$e');
    }
  }

  Future<void> _paidByQr(Qris q) {
    _timer?.cancel();
    return _save(Payment(PayMethod.qrisDynamic, q.amount, reference: q.reference, paymentId: q.id, issuer: q.issuer));
  }

  Future<void> _pay(double total) {
    final m = _method!;
    return _save(
      Payment(
        m,
        total,
        cashReceived: m == PayMethod.cash ? _received : null,
        reference: m == PayMethod.cash ? null : _code.text.trim(),
      ),
    );
  }

  Future<void> _save(Payment payment) => _guard(() async {
    final key = await confirmCart(ref, payment: payment, ticket: _ticket);
    if (mounted) context.go('/receipt/$key');
  });

  Future<void> _guard(Future<void> Function() run) async {
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      await run();
    } catch (e) {
      if (mounted) setState(() => _error = '$e');
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final priced = ref.watch(pricedCartProvider);
    final total = priced.total.toDouble();
    final event = ref.watch(sessionEventProvider);
    final staff = ref.watch(signedInProvider)?.name ?? '';
    final online = ref.isOnline;
    final methods = [for (final c in event?.paymentMethods ?? const <String>[]) ?PayMethod.of(c)];
    final m = _method;
    final qr = _qr;
    final (String label, VoidCallback? action) = switch (m) {
      null => ('', null),
      PayMethod.cash when _received < total => ('Enter at least ${rupiah(total)}', null),
      PayMethod.cash => ('Paid · change ${rupiah(_received - total)}', () => _pay(total)),
      PayMethod.qrisDynamic when qr != null && !qr.pending => ('Make a new QR', _newQr),
      PayMethod.qrisDynamic => ('Check status', qr == null ? null : _checkQr),
      _ => ('Paid by ${m.label}', _code.text.trim().length >= 4 ? () => _pay(total) : null),
    };

    return PopScope(
      canPop: _qr == null,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop) _leave(() => context.pop());
      },
      child: Scaffold(
        body: SafeArea(
          child: Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 520),
              child: Padding(
                padding: const EdgeInsets.fromLTRB(8, 8, 16, 16),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Row(
                      children: [
                        BackButton(onPressed: () => _leave(m == null ? () => context.pop() : () => _pick(null))),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text('Payment', style: AppText.heading.copyWith(fontWeight: FontWeight.w900)),
                              Text([?event?.name, staff].join(' · '), style: AppText.caption),
                            ],
                          ),
                        ),
                        Pill(
                          online ? 'Online' : 'Offline',
                          color: online ? Brand.successInk : Brand.warningInk,
                          background: online ? Brand.successSoft : Brand.warningSoft,
                        ),
                      ],
                    ),
                    const SizedBox(height: 14),
                    Container(
                      padding: const EdgeInsets.all(16),
                      decoration: BoxDecoration(color: Brand.forest, borderRadius: BorderRadius.circular(16)),
                      child: Row(
                        children: [
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text('Total to pay', style: AppText.caption.copyWith(color: Brand.greenPale)),
                                Text(rupiah(total), style: AppText.total.copyWith(color: Colors.white)),
                              ],
                            ),
                          ),
                          Text(
                            [itemCount(ref.watch(cartProvider).count), ?priced.promotionName].join('\n'),
                            textAlign: TextAlign.right,
                            style: AppText.caption.copyWith(color: Brand.greenPale),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(height: 18),
                    Expanded(
                      child: SingleChildScrollView(
                        child: switch (m) {
                          null => _Methods(methods, online: online, onPick: _pick),
                          PayMethod.cash => _CashForm(_cash, total, onChanged: () => setState(() {})),
                          PayMethod.qrisDynamic => _QrView(qr, store: ref.watch(deviceProvider)?.storeName ?? ''),
                          _ => _ApprovalForm(_code, m, total, onChanged: () => setState(() {})),
                        },
                      ),
                    ),
                    if (_error != null)
                      Padding(
                        padding: const EdgeInsets.only(bottom: 8),
                        child: Text(_error!, style: AppText.label.copyWith(color: Brand.errorInk)),
                      ),
                    if (m != null) ...[
                      BrandButton(text: label, loading: _saving, onPressed: action),
                      TextButton(
                        onPressed: _saving ? null : () => _leave(() => _pick(null)),
                        child: const Text('Change method'),
                      ),
                    ],
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _QrView extends StatelessWidget {
  const _QrView(this.qr, {required this.store});

  final Qris? qr;
  final String store;

  @override
  Widget build(BuildContext context) {
    final q = qr;
    if (q == null) {
      return const Padding(
        padding: EdgeInsets.all(40),
        child: Center(child: CircularProgressIndicator()),
      );
    }
    final left = q.expiresAt.difference(DateTime.now());
    final clock = left.isNegative
        ? '00:00'
        : '${left.inMinutes.toString().padLeft(2, '0')}:${(left.inSeconds % 60).toString().padLeft(2, '0')}';
    return Column(
      children: [
        Text('${store.toUpperCase()} · QRIS', style: AppText.label.copyWith(color: Brand.slate)),
        const SizedBox(height: 10),
        Opacity(
          opacity: q.pending ? 1 : 0.2,
          child: Container(
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(color: Colors.white, borderRadius: BorderRadius.circular(16)),
            child: q.qrContent == null
                ? const SizedBox.square(dimension: 240)
                : QrImageView(data: q.qrContent!, size: 240, backgroundColor: Colors.white),
          ),
        ),
        const SizedBox(height: 10),
        Text(rupiah(q.amount), style: AppText.total),
        const SizedBox(height: 6),
        Text(
          q.pending
              ? 'Waiting for payment · expires in $clock'
              : 'Not paid in 10 minutes. Make a new QR or choose another method.',
          textAlign: TextAlign.center,
          style: AppText.body.copyWith(color: q.pending ? Brand.slate : Brand.warningInk),
        ),
      ],
    );
  }
}

class _Methods extends StatelessWidget {
  const _Methods(this.methods, {required this.online, required this.onPick});

  final List<PayMethod> methods;
  final bool online;
  final ValueChanged<PayMethod> onPick;

  static const _icons = {
    PayMethod.cash: Icons.payments_outlined,
    PayMethod.cardEdc: Icons.credit_card,
    PayMethod.qrisEdc: Icons.qr_code_2,
    PayMethod.qrisDynamic: Icons.qr_code_scanner,
  };

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('Choose a payment method', style: AppText.subhead),
        const SizedBox(height: 10),
        GridView.count(
          crossAxisCount: 2,
          shrinkWrap: true,
          physics: const NeverScrollableScrollPhysics(),
          mainAxisSpacing: 10,
          crossAxisSpacing: 10,
          childAspectRatio: 1.6,
          children: [
            for (final m in methods)
              Opacity(
                opacity: m == PayMethod.qrisDynamic && !online ? 0.45 : 1,
                child: Material(
                  color: Brand.surface,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(16),
                    side: const BorderSide(color: Brand.divider),
                  ),
                  child: InkWell(
                    borderRadius: BorderRadius.circular(16),
                    onTap: m == PayMethod.qrisDynamic && !online ? null : () => onPick(m),
                    child: Padding(
                      padding: const EdgeInsets.all(14),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        mainAxisAlignment: MainAxisAlignment.spaceBetween,
                        children: [
                          CircleAvatar(
                            backgroundColor: Brand.greenSoft,
                            child: Icon(_icons[m], color: Brand.greenPressed),
                          ),
                          Text(m.label, style: AppText.bodyLarge.copyWith(color: Brand.forest)),
                          if (m == PayMethod.qrisDynamic && !online) Text('Needs internet', style: AppText.caption),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
          ],
        ),
        if (!online) ...[
          const SizedBox(height: 12),
          Text(
            'Offline: Cash, Card EDC and QRIS EDC. The order is saved on this phone and sent when the signal is back.',
            style: AppText.caption.copyWith(color: Brand.warningInk),
          ),
        ],
      ],
    );
  }
}

class _CashForm extends StatelessWidget {
  const _CashForm(this.controller, this.total, {required this.onChanged});

  final TextEditingController controller;
  final double total;
  final VoidCallback onChanged;

  @override
  Widget build(BuildContext context) {
    final received = double.tryParse(controller.text.replaceAll('.', '')) ?? 0;
    final short = received < total;
    double up(int step) => (total / step).ceil() * step.toDouble();
    final quick = {total, up(10000), up(50000), up(100000)}.toList();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('Cash received', style: AppText.subhead),
        const SizedBox(height: 8),
        TextField(
          controller: controller,
          autofocus: true,
          keyboardType: TextInputType.number,
          inputFormatters: [_Thousands()],
          style: AppText.total,
          decoration: const InputDecoration(prefixText: 'Rp ', hintText: '0'),
          onChanged: (_) => onChanged(),
        ),
        const SizedBox(height: 10),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            for (final (i, v) in quick.indexed)
              ChoiceChip(
                label: Text(i == 0 ? 'Exact' : rupiah(v)),
                selected: received == v,
                onSelected: (_) {
                  controller.text = _group(v);
                  onChanged();
                },
              ),
          ],
        ),
        const SizedBox(height: 14),
        Container(
          padding: const EdgeInsets.all(14),
          decoration: BoxDecoration(
            color: short ? Brand.warningSoft : Brand.successSoft,
            borderRadius: BorderRadius.circular(14),
          ),
          child: Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Text(short ? 'Still short' : 'Change', style: AppText.body),
              Text(
                rupiah(short ? total - received : received - total),
                style: AppText.heading.copyWith(color: short ? Brand.warningInk : Brand.successInk),
              ),
            ],
          ),
        ),
      ],
    );
  }
}

String _group(num v) => rupiah(v).substring(3);

/// Groups the cash amount as it is typed: 150000 -> 150.000.
class _Thousands extends TextInputFormatter {
  @override
  TextEditingValue formatEditUpdate(TextEditingValue old, TextEditingValue value) {
    final digits = value.text.replaceAll(RegExp(r'\D'), '');
    final text = digits.isEmpty ? '' : _group(int.parse(digits));
    return TextEditingValue(
      text: text,
      selection: TextSelection.collapsed(offset: text.length),
    );
  }
}

class _ApprovalForm extends StatelessWidget {
  const _ApprovalForm(this.controller, this.method, this.total, {required this.onChanged});

  final TextEditingController controller;
  final PayMethod method;
  final double total;
  final VoidCallback onChanged;

  @override
  Widget build(BuildContext context) {
    final amount = rupiah(total);
    final steps = method == PayMethod.qrisEdc
        ? ['On the bank\'s card machine choose QRIS and enter $amount.', 'The customer scans the QR on the machine.']
        : ['Enter $amount on the bank\'s card machine.'];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (final (i, s) in [...steps, 'When it prints approved, type the approval code.'].indexed)
          Padding(
            padding: const EdgeInsets.only(bottom: 6),
            child: Text('${i + 1}. $s', style: AppText.body),
          ),
        const SizedBox(height: 10),
        TextField(
          controller: controller,
          autofocus: true,
          maxLength: 12,
          textCapitalization: TextCapitalization.characters,
          inputFormatters: [FilteringTextInputFormatter.allow(RegExp('[0-9A-Za-z]'))],
          decoration: const InputDecoration(labelText: 'Approval code', hintText: 'e.g. 482913'),
          onChanged: (_) => onChanged(),
        ),
        Text("Printed as APPR CODE on the machine's slip.", style: AppText.caption),
      ],
    );
  }
}
