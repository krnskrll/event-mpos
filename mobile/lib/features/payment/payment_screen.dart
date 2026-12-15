import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../app/theme.dart';
import '../../app/widgets.dart';
import '../../core/connectivity.dart';
import '../../core/format/money.dart';
import '../../data/cart/cart_notifier.dart';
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

  @override
  void dispose() {
    _cash.dispose();
    _code.dispose();
    super.dispose();
  }

  double get _received => double.tryParse(_cash.text.replaceAll('.', '')) ?? 0;

  void _pick(PayMethod? m) => setState(() {
    _method = m;
    _cash.clear();
    _code.clear();
    _error = null;
  });

  Future<void> _pay(double total) async {
    final m = _method!;
    setState(() => _saving = true);
    try {
      final key = await confirmCart(
        ref,
        payment: Payment(
          m,
          total,
          cashReceived: m == PayMethod.cash ? _received : null,
          reference: m == PayMethod.cash ? null : _code.text.trim(),
        ),
      );
      if (mounted) context.go('/receipt/$key');
    } catch (e) {
      setState(() => _error = '$e');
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
    final (String label, bool ready) = switch (m) {
      null => ('', false),
      PayMethod.cash when _received < total => ('Enter at least ${rupiah(total)}', false),
      PayMethod.cash => ('Paid · change ${rupiah(_received - total)}', true),
      _ => ('Paid by ${m.label}', _code.text.trim().length >= 4),
    };

    return Scaffold(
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
                      BackButton(onPressed: m == null ? () => context.pop() : () => _pick(null)),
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
                    BrandButton(text: label, loading: _saving, onPressed: ready ? () => _pay(total) : null),
                    TextButton(onPressed: _saving ? null : () => _pick(null), child: const Text('Change method')),
                  ],
                ],
              ),
            ),
          ),
        ),
      ),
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
              Material(
                color: Brand.surface,
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(16),
                  side: const BorderSide(color: Brand.divider),
                ),
                child: InkWell(
                  borderRadius: BorderRadius.circular(16),
                  onTap: () => onPick(m),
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
                      ],
                    ),
                  ),
                ),
              ),
          ],
        ),
        if (!online) ...[
          const SizedBox(height: 12),
          Text(
            'Offline: the order is saved on this phone and sent when the signal is back.',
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
        Text(
          "Printed as APPR CODE on the machine's slip. Only the slip counts, never the customer's screenshot.",
          style: AppText.caption,
        ),
      ],
    );
  }
}
