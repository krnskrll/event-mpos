import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';

import '../../app/theme.dart';
import '../../app/widgets.dart';
import '../../core/connectivity.dart';
import '../../core/format/money.dart';
import '../../data/cart/cart_notifier.dart';
import '../../data/order/order_repository.dart';
import '../../data/promotion/promotion_repository.dart';
import '../../data/session/session.dart';
import '../../domain/cart.dart';
import '../../domain/payment.dart';
import '../../domain/promotion.dart';
import '../../domain/receipt.dart';
import 'draft_dialogs.dart';

/// Confirms the cart on the device (final number + receipt), online or offline; the upload follows.
Future<String> confirmCart(WidgetRef ref, {Payment? payment, SaleTicket? ticket}) async {
  final staff = ref.read(signedInProvider)!;
  final key = await ref
      .read(orderRepositoryProvider)
      .confirm(
        ref.read(sessionEventProvider)!,
        ref.read(cartProvider),
        ref.read(pricedCartProvider),
        staffId: staff.id,
        staffName: staff.name,
        storeName: ref.read(deviceProvider)?.storeName ?? '',
        receipt: ref.read(deviceProvider)?.receipt ?? const ReceiptSettings(),
        payment: payment,
        ticket: ticket,
      );
  ref.read(cartProvider.notifier).clear();
  return key;
}

/// The order being built: customer, lines, promotion, total and Confirm. The tablet's side panel and
/// the phone's cart page both show this; [leading] is the phone's back button.
class OrderPanel extends ConsumerStatefulWidget {
  const OrderPanel({super.key, this.leading});

  final Widget? leading;

  @override
  ConsumerState<OrderPanel> createState() => _OrderPanelState();
}

class _OrderPanelState extends ConsumerState<OrderPanel> {
  bool _confirming = false;
  String? _error;

  /// Flow A: confirm and print the order slip. Flow B goes to the payment screen first.
  Future<void> _confirm() async {
    if (ref.read(sessionEventProvider)?.payElsewhere != true) {
      context.push('/pay');
      return;
    }
    setState(() {
      _confirming = true;
      _error = null;
    });
    try {
      final key = await confirmCart(ref);
      if (mounted) context.push('/receipt/$key');
    } catch (e) {
      setState(() => _error = '$e');
    } finally {
      if (mounted) setState(() => _confirming = false);
    }
  }

  Future<void> _clear() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Clear this order?'),
        content: const Text('All items and the customer are removed. Save it as a draft first to keep it.'),
        actions: [
          TextButton(onPressed: () => Navigator.pop(context, false), child: const Text('Keep')),
          TextButton(
            onPressed: () => Navigator.pop(context, true),
            style: TextButton.styleFrom(foregroundColor: Brand.errorInk),
            child: const Text('Clear'),
          ),
        ],
      ),
    );
    if (ok == true) ref.read(cartProvider.notifier).clear();
  }

  @override
  Widget build(BuildContext context) {
    final cart = ref.watch(cartProvider);
    final priced = ref.watch(pricedCartProvider);
    final drafts = ref.watch(draftsProvider).value?.length ?? 0;
    final notifier = ref.read(cartProvider.notifier);
    final online = ref.isOnline;
    final promotions = ref.watch(promotionsProvider).value ?? const <Promotion>[];

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Row(
          children: [
            ?widget.leading,
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('Current order', style: AppText.heading.copyWith(fontWeight: FontWeight.w900)),
                  Text(itemCount(cart.count), style: AppText.caption),
                ],
              ),
            ),
            FilledButton.tonal(
              onPressed: () => showDraftsDialog(context, ref),
              style: FilledButton.styleFrom(minimumSize: const Size(0, 40)),
              child: Text(drafts > 0 ? 'Drafts · $drafts' : 'Drafts'),
            ),
            if (cart.items.isNotEmpty) ...[
              const SizedBox(width: 6),
              IconButton(
                onPressed: _clear,
                tooltip: 'Clear order',
                icon: const Icon(Icons.delete_outline, size: 20),
                style: IconButton.styleFrom(backgroundColor: Brand.errorSoft, foregroundColor: Brand.errorInk),
              ),
            ],
          ],
        ),
        const SizedBox(height: 14),
        if (promotions.any((p) => p.emailOnly)) _EmailCard(promotions),
        Expanded(
          child: priced.items.isEmpty
              ? const EmptyState('No items yet.\nTap + on a product to add it.', icon: Icons.shopping_basket_outlined)
              : ListView.separated(
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  itemCount: priced.items.length,
                  separatorBuilder: (_, _) => const Divider(),
                  itemBuilder: (_, i) {
                    final item = priced.items[i];
                    final limit = online ? item.product.available(item.variant?.id) : null;
                    return _OrderLine(
                      item,
                      onMinus: () => notifier.adjust(item.key, -1),
                      onPlus: limit == null || item.qty < limit ? () => notifier.adjust(item.key, 1) : null,
                    );
                  },
                ),
        ),
        if (priced.discount.toDouble() > 0) ...[
          _PromoBox(priced.promotionName ?? 'Discount', priced.discount.toDouble()),
          const SizedBox(height: 10),
        ],
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          children: [
            Text('Subtotal', style: AppText.body.copyWith(color: Brand.muted)),
            Text(rupiah(priced.subtotal.toDouble()), style: AppText.body),
          ],
        ),
        const Padding(padding: EdgeInsets.symmetric(vertical: 10), child: Divider()),
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          crossAxisAlignment: CrossAxisAlignment.baseline,
          textBaseline: TextBaseline.alphabetic,
          children: [
            Text('Total', style: AppText.bodyLarge.copyWith(color: Brand.forest)),
            Text(rupiah(priced.total.toDouble()), style: AppText.total),
          ],
        ),
        if (_error != null)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Text(_error!, style: AppText.label.copyWith(color: Brand.errorInk)),
          ),
        const SizedBox(height: 14),
        BrandButton(
          text: ref.watch(sessionEventProvider)?.payElsewhere == true ? 'Confirm order' : 'Checkout',
          loading: _confirming,
          onPressed: cart.items.isEmpty ? null : _confirm,
        ),
      ],
    );
  }
}

/// The customer's email for an email-only promotion: checked online against the promotion lists
/// (the server checks again on upload). Offline it cannot be checked, so no member discount.
class _EmailCard extends ConsumerStatefulWidget {
  const _EmailCard(this.promotions);

  final List<Promotion> promotions;

  @override
  ConsumerState<_EmailCard> createState() => _EmailCardState();
}

class _EmailCardState extends ConsumerState<_EmailCard> {
  final _email = TextEditingController();
  bool _checking = false;
  String? _error;

  @override
  void dispose() {
    _email.dispose();
    super.dispose();
  }

  Future<void> _check() async {
    final email = _email.text.trim().toLowerCase();
    if (email.isEmpty) return;
    setState(() {
      _checking = true;
      _error = null;
    });
    try {
      final ids = await ref.read(emailCheckProvider)(ref.read(sessionEventProvider)!.id, email);
      ref.read(cartProvider.notifier).setEmail(email, ids);
    } catch (e) {
      setState(() => _error = '$e');
    } finally {
      if (mounted) setState(() => _checking = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final cart = ref.watch(cartProvider);
    final online = ref.isOnline;
    final email = cart.email;
    if (email != null) {
      final names = [
        for (final p in widget.promotions)
          if (cart.emailPromotionIds.contains(p.id)) p.name,
      ];
      final registered = names.isNotEmpty;
      return Container(
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: registered ? Brand.successSoft : Brand.warningSoft,
          borderRadius: BorderRadius.circular(16),
        ),
        child: Row(
          children: [
            Icon(
              registered ? Icons.check_circle : Icons.info_outline,
              color: registered ? Brand.successInk : Brand.warningInk,
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    email,
                    style: AppText.body.copyWith(fontWeight: FontWeight.w700, color: Brand.forest),
                  ),
                  Text(
                    registered ? 'Registered · ${names.join(', ')}' : 'Not registered',
                    style: AppText.caption.copyWith(color: registered ? Brand.successInk : Brand.warningInk),
                  ),
                ],
              ),
            ),
            TextButton(
              onPressed: () {
                _email.text = email;
                ref.read(cartProvider.notifier).setEmail(null);
              },
              child: const Text('Change'),
            ),
          ],
        ),
      );
    }
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: Brand.surface,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: Brand.divider),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            'Email',
            style: AppText.body.copyWith(fontWeight: FontWeight.w700, color: Brand.forest),
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _email,
                  keyboardType: TextInputType.emailAddress,
                  autocorrect: false,
                  enabled: online,
                  decoration: const InputDecoration(hintText: 'name@email.com', isDense: true),
                  onSubmitted: (_) => _check(),
                ),
              ),
              const SizedBox(width: 8),
              FilledButton(
                onPressed: online && !_checking ? _check : null,
                child: Text(_checking ? 'Checking…' : 'Check'),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            _error ??
                (online
                    ? 'Optional. A registered email gets the member promotion.'
                    : "No internet: can't check the email. Continue without the member discount, or wait for the connection."),
            style: AppText.caption.copyWith(color: _error != null || !online ? Brand.warningInk : Brand.muted),
          ),
        ],
      ),
    );
  }
}

class _OrderLine extends StatelessWidget {
  const _OrderLine(this.item, {required this.onMinus, this.onPlus});

  final CartItem item;
  final VoidCallback onMinus;
  final VoidCallback? onPlus;

  @override
  Widget build(BuildContext context) {
    final unit = rupiah(item.unitPrice.toDouble());
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 8),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          ClipRRect(
            borderRadius: BorderRadius.circular(12),
            child: SizedBox.square(dimension: 56, child: ProductImage(item.product.imageUrl)),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      child: Text(item.product.name, style: AppText.body.copyWith(fontWeight: FontWeight.w700)),
                    ),
                    const SizedBox(width: 8),
                    Text(
                      rupiah(item.lineTotal.toDouble()),
                      style: AppText.body.copyWith(color: Brand.forest, fontWeight: FontWeight.w900),
                    ),
                  ],
                ),
                Text(item.variant == null ? unit : '${item.variant!.name} · $unit', style: AppText.caption),
                const SizedBox(height: 6),
                QtyStepper(qty: item.qty, onMinus: onMinus, onPlus: onPlus),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// The applied promotion, in gold: gold always means money saved.
class _PromoBox extends StatelessWidget {
  const _PromoBox(this.name, this.amount);

  final String name;
  final double amount;

  @override
  Widget build(BuildContext context) {
    final style = AppText.label.copyWith(color: Brand.goldInk);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 11),
      decoration: BoxDecoration(color: Brand.goldSoft, borderRadius: BorderRadius.circular(14)),
      child: Row(
        children: [
          const Icon(Icons.sell_outlined, size: 18, color: Brand.goldInk),
          const SizedBox(width: 10),
          Expanded(child: Text(name, style: style)),
          Text('−${rupiah(amount)}', style: style.copyWith(fontWeight: FontWeight.w900)),
        ],
      ),
    );
  }
}
