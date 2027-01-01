import UIKit

@main
final class Main: UIResponder, UIApplicationDelegate {
    func application(_ app: UIApplication, didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        Radio.shared.begin()
        return true
    }

    func application(_ app: UIApplication, configurationForConnecting session: UISceneSession, options: UIScene.ConnectionOptions) -> UISceneConfiguration {
        let car = session.role == .carTemplateApplication
        let c = UISceneConfiguration(name: car ? "Car" : "Page", sessionRole: session.role)
        c.delegateClass = car ? Car.self : Window.self
        return c
    }
}

final class Window: UIResponder, UIWindowSceneDelegate {
    var window: UIWindow?

    func scene(_ scene: UIScene, willConnectTo session: UISceneSession, options: UIScene.ConnectionOptions) {
        guard let scene = scene as? UIWindowScene else { return }
        window = UIWindow(windowScene: scene)
        window?.rootViewController = Page()
        window?.makeKeyAndVisible()
    }
}
