import 'package:flutter_test/flutter_test.dart';
import 'package:mpos/domain/cart.dart';
import 'package:decimal/decimal.dart';
import 'package:mpos/domain/customer.dart';
import 'package:mpos/domain/product.dart';
import 'package:mpos/domain/promotion.dart';

void main() {
  test('qtyOf adds up every variant of a product', () {
    final cart = Cart(items: {cartKey('p1', 'rose'): 2, cartKey('p1', 'nude'): 1, cartKey('p2', null): 4});
    expect([cart.qtyOf('p1'), cart.qtyOf('p2'), cart.qtyOf('p3')], [3, 4, 0]);
  });

  test('a cart without a customer sells to Walk-in', () {
    expect(const Cart().buyer.name, 'Walk-in');
    const aisha = Customer(name: 'Aisha', source: CustomerSource.manual);
    expect(const Cart(customer: aisha).buyer, aisha);
  });

  group('email-only promotion', () {
    const serum = Product(id: 'p1', sku: 'S', name: 'Serum', price: 200000, barcodes: [], remainingStock: 5);
    final member = Promotion(
      id: 'm25',
      name: 'Member Parastore 25%',
      type: PromotionType.percentage,
      percentOff: Decimal.fromInt(25),
      emailOnly: true,
    );
    final everyone = Promotion(
      id: 'all5',
      name: 'Diskon 5%',
      type: PromotionType.percentage,
      percentOff: Decimal.fromInt(5),
    );
    PricedCart priced(Cart cart) => PricedCart.of(cart, const [serum], [member, everyone], DateTime(2026, 12, 10));
    final items = {cartKey('p1', null): 1};

    test('applies only after an online check names it', () {
      expect(priced(Cart(items: items)).promotionName, 'Diskon 5%');
      expect(priced(Cart(items: items, email: 'andi@mail.com')).promotionName, 'Diskon 5%');
      final checked = priced(Cart(items: items, email: 'rina@gmail.com', emailPromotionIds: const {'m25'}));
      expect((checked.promotionName, checked.discount), ('Member Parastore 25%', Decimal.fromInt(50000)));
    });

    test('the checked email survives a parked draft', () {
      final cart = Cart.fromJson(
        Cart(items: items, email: 'rina@gmail.com', emailPromotionIds: const {'m25'}).toJson(),
      );
      expect(cart.email, 'rina@gmail.com');
      expect(cart.emailPromotionIds, {'m25'});
      expect(Cart.fromJson({'items': <String, int>{}}).emailPromotionIds, isEmpty);
    });
  });
}
