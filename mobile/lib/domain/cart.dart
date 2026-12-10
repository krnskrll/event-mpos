import 'package:decimal/decimal.dart';

import 'customer.dart';
import 'product.dart';
import 'promotion.dart';

/// Lines are keyed "productId|variantId" so each shade is its own line.
String cartKey(String productId, String? variantId) => '$productId|${variantId ?? ''}';

({String productId, String? variantId}) parseCartKey(String key) {
  final [productId, variantId] = key.split('|');
  return (productId: productId, variantId: variantId.isEmpty ? null : variantId);
}

/// The sale being built: quantities per line key, the customer, and the email an online check found
/// on the lists of [emailPromotionIds].
class Cart {
  const Cart({this.items = const {}, this.customer, this.email, this.emailPromotionIds = const {}});

  factory Cart.fromJson(Map<String, dynamic> json) => Cart(
    items: Map<String, int>.from(json['items']),
    customer: json['customer'] == null ? null : Customer.fromJson(json['customer']),
    email: json['email'],
    emailPromotionIds: Set<String>.from(json['emailPromotionIds'] ?? const []),
  );

  final Map<String, int> items;
  final Customer? customer;
  final String? email;
  final Set<String> emailPromotionIds;

  Cart withItems(Map<String, int> items) =>
      Cart(items: items, customer: customer, email: email, emailPromotionIds: emailPromotionIds);

  bool get isEmpty => items.isEmpty && customer == null;

  /// Who the order is for: the identified customer, else Walk-in.
  Customer get buyer => customer ?? Customer.walkIn;
  int get count => items.values.fold(0, (sum, qty) => sum + qty);

  /// Units of [productId] in the cart, across all its variants.
  int qtyOf(String productId) =>
      items.entries.where((e) => parseCartKey(e.key).productId == productId).fold(0, (sum, e) => sum + e.value);

  Map<String, dynamic> toJson() => {
    'items': items,
    'customer': customer?.toJson(),
    'email': email,
    'emailPromotionIds': emailPromotionIds.toList(),
  };
}

class CartItem {
  const CartItem(this.key, this.product, this.variant, this.qty);

  final String key;
  final Product product;
  final ProductVariant? variant;
  final int qty;

  Decimal get unitPrice => Decimal.parse((variant?.price ?? product.price).toString());
  Decimal get lineTotal => unitPrice * Decimal.fromInt(qty);
  String get displayName => variant == null ? product.name : '${product.name} — ${variant!.name}';
}

/// The cart with prices and the best promotion applied (a preview; the server confirms).
class PricedCart {
  const PricedCart(this.items, this.subtotal, this.discount, this.promotionName);

  factory PricedCart.of(Cart cart, List<Product> products, List<Promotion> promotions, DateTime now) {
    final byId = {for (final p in products) p.id: p};
    final items = [
      for (final MapEntry(:key, value: qty) in cart.items.entries)
        if (byId[parseCartKey(key).productId] case final product?)
          CartItem(key, product, product.variants.where((v) => v.id == parseCartKey(key).variantId).firstOrNull, qty),
    ];
    final subtotal = items.fold(Decimal.zero, (sum, i) => sum + i.lineTotal);
    final applied = PromotionEngine.best(
      [for (final i in items) PricedLine(i.product.id, i.unitPrice, i.qty)],
      [
        for (final p in promotions)
          if (!p.emailOnly || cart.emailPromotionIds.contains(p.id)) p,
      ],
      now,
    );
    return PricedCart(items, subtotal, applied?.discount ?? Decimal.zero, applied?.promotion.name);
  }

  final List<CartItem> items;
  final Decimal subtotal;
  final Decimal discount;
  final String? promotionName;

  Decimal get total => subtotal - discount;
}
